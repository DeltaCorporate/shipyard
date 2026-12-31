package monitoring

import (
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
)

// Alerts must work on both sides of UTC: SQLite compares dates as text.
func TestAlertsFollowTheMetrics(t *testing.T) {
	for _, hours := range []int{-8, 2} {
		local := time.Local
		time.Local = time.FixedZone("test", hours*3600)
		t.Cleanup(func() { time.Local = local })

		t.Setenv("HOME", t.TempDir())
		db, err := database.NewDB()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		id, err := db.GetOrCreateApp("blog")
		if err != nil {
			t.Fatal(err)
		}
		c := &Collector{db: db}
		app := App{ID: id, Name: "blog"}
		measure := func(millicores, megabytes float64) []database.AppAlert {
			t.Helper()
			now := time.Now()
			for _, pod := range []float64{1, 0.1} { // the last pod does almost nothing
				for kind, value := range map[MetricType]float64{MetricTypeCPU: millicores, MetricTypeMemory: megabytes * 1024 * 1024} {
					if err := storeMetrics(c.db, []Metric{{AppID: id, Type: kind, Value: value * pod, PodName: "blog", Timestamp: now}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := c.checkAlerts(app); err != nil {
				t.Fatal(err)
			}
			alerts, err := db.GetAlerts("blog", true)
			if err != nil {
				t.Fatal(err)
			}
			return alerts
		}

		// A measure of an older version, in local time
		old := time.Now().Add(-time.Minute)
		if _, err := db.GetConnection().Exec(`INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
			VALUES (?, 'cpu', 5, '', 'blog', ?)`, id, old); err != nil {
			t.Fatal(err)
		}

		alerts := measure(990, 612)
		if len(alerts) != 2 {
			t.Fatalf("UTC%+d: got %+v", hours, alerts)
		}
		if a := alerts[1]; a.AlertType != "memory_high" || a.Threshold != MemoryThresholdMB || a.CurrentValue != 612 {
			t.Errorf("UTC%+d: got %+v", hours, a)
		}
		if age := time.Since(alerts[0].CreatedAt); age < 0 || age > time.Minute {
			t.Errorf("UTC%+d: the alert is %v old", hours, age)
		}
		if alerts := measure(100, 50); len(alerts) != 0 {
			t.Errorf("UTC%+d: still active: %+v", hours, alerts)
		}
	}
}

func TestCPUThreshold(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := CPUThreshold(db, "blog"); err == nil {
		t.Error("an unknown app has a threshold")
	}
	id, _ := db.GetOrCreateApp("blog")
	if got, err := CPUThreshold(db, "blog"); got != 80 || err != nil {
		t.Errorf("default: %v, %v", got, err)
	}
	if _, err := db.GetConnection().Exec("INSERT INTO monitoring_config (app_id, cpu_threshold) VALUES (?, 60)", id); err != nil {
		t.Fatal(err)
	}
	if got, err := CPUThreshold(db, "blog"); got != 60 || err != nil {
		t.Errorf("changed: %v, %v", got, err)
	}
}
