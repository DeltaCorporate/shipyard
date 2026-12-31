package cmd

import (
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
)

// The collector stores millicores and bytes for each pod.
func TestMetricsUnits(t *testing.T) {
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
	for minutes, use := range []float64{1, 3} { // two collections of two pods
		for _, pod := range []string{"a", "b"} {
			for kind, value := range map[string]float64{"cpu": 250, "memory": 100 * 1024 * 1024} {
				if _, err := db.GetConnection().Exec(
					"INSERT INTO metrics (app_id, metric_type, value, pod_name, timestamp) VALUES (?, ?, ?, ?, ?)",
					id, kind, value*use, pod, time.Now().UTC().Truncate(time.Hour).Add(time.Duration(minutes)*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, name := range []string{"", "blog"} {
		got, err := getMetricsForPeriod(db, name, 2*time.Hour)
		if err != nil || len(got) != 1 {
			t.Fatalf("got %+v, %v", got, err)
		}
		if m := got[0]; m.AvgCPU != 100 || m.MaxCPU != 150 || m.AvgMemory != 400 || m.MaxMemory != 600 || m.DataPoints != 8 {
			t.Errorf("got %+v", m)
		}
	}
	if _, err := getMetricsForPeriod(db, "nobody", time.Hour); err == nil {
		t.Error("an unknown app has metrics")
	}
}
