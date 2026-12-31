package monitoring

import (
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
)

// The dashboard adds up the pods of the last collection: half of it would be a wrong total.
func TestStoreMetricsIsAllOrNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.GetOrCreateApp("blog"); err != nil {
		t.Fatal(err)
	}
	stored := func() (count int) {
		if err := db.GetConnection().QueryRow("SELECT COUNT(*) FROM metrics").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	valid := Metric{AppID: 1, Type: MetricTypeCPU, Value: 1, PodName: "a", Timestamp: time.Now()}
	if err := storeMetrics(db, []Metric{valid, {AppID: 99, Type: MetricTypeCPU, Timestamp: time.Now()}}); err == nil || stored() != 0 {
		t.Errorf("error %v, %d metrics stored", err, stored())
	}
	if err := storeMetrics(db, []Metric{valid, valid}); err != nil || stored() != 2 {
		t.Errorf("error %v, %d metrics stored", err, stored())
	}
}
