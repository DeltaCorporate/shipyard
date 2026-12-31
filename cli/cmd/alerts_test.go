package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
)

func TestAlerts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, a := range [][3]string{{"blog", "warning", "CPU"}, {"shop", "critical", "Memory"}, {"blog", "warning", "Old"}} {
		if err := db.SaveAlert(a[0], "cpu_high", 80, 90, a[1], a[2]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.ResolveAlert(3); err != nil {
		t.Fatal(err)
	}
	if err := db.ResolveAlert(3); err == nil {
		t.Error("a resolved alert was resolved again")
	}
	if err := db.AcknowledgeAlert(1); err != nil {
		t.Fatal(err)
	}

	list := func(alerts []database.AppAlert, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, a := range alerts {
			got = append(got, a.AppName+":"+a.Message+":"+a.State())
		}
		return strings.Join(got, " ")
	}
	for name, tc := range map[string][2]string{
		"active":        {list(db.GetAlerts("", true)), "shop:Memory:active blog:CPU:acknowledged"},
		"active of one": {list(db.GetAlerts("blog", true)), "blog:CPU:acknowledged"},
		"history":       {list(alertHistory(db, "blog", time.Now().Add(-time.Hour))), "blog:CPU:acknowledged blog:Old:resolved"},
		"later":         {list(alertHistory(db, "blog", time.Now().Add(time.Hour))), "blog:CPU:acknowledged"},
	} {
		if tc[0] != tc[1] {
			t.Errorf("%s: got %s, want %s", name, tc[0], tc[1])
		}
	}
	if _, err := db.GetAlerts("typo", true); err == nil {
		t.Error("an unknown app has no error")
	}

	// Older versions stored local times
	for _, zone := range []string{"+0100 CET", "+0530 +0530", "-0300 -03", "+0545 +0545 m=+0.12"} {
		if _, err := db.GetConnection().Exec("UPDATE alerts SET created_at = ? WHERE id = 1", "2026-01-15 14:30:00.5 "+zone); err != nil {
			t.Fatal(err)
		}
		alerts, err := db.GetAlerts("blog", true)
		if err != nil || alerts[0].CreatedAt.Format("15:04 -0700") != "14:30 "+zone[:5] {
			t.Errorf("%s: %+v, %v", zone, alerts, err)
		}
	}

	alerts, _ := db.GetAlerts("shop", true)
	var table, json strings.Builder
	if err := writeAlertsTable(&table, alerts, alerts[0].CreatedAt.Add(90*time.Minute)); err != nil || !strings.Contains(table.String(), "1.5h") {
		t.Errorf("%s, %v", table.String(), err)
	}
	if err := writeAlertsJSON(&json, nil); err != nil || strings.TrimSpace(json.String()) != "[]" {
		t.Errorf("%s, %v", json.String(), err)
	}
}

func TestFollowShowsEachEventOnce(t *testing.T) {
	now := time.Now()
	started := k8s.AppEvent{ID: "a/1", Time: now, Type: "normal", Reason: "Started"}
	crash := k8s.AppEvent{ID: "b/1", Time: now, Type: "warning", Reason: "BackOff"}
	again := crash
	again.ID, again.Count = "b/2", 2

	var out strings.Builder
	seen := printNewEvents(&out, []k8s.AppEvent{started, crash}, nil)
	seen = printNewEvents(&out, []k8s.AppEvent{started, crash}, seen)
	printNewEvents(&out, []k8s.AppEvent{started, again}, seen)
	if got := out.String(); strings.Count(got, "\n") != 3 || !strings.Contains(got, "BackOff (x2)") {
		t.Errorf("got:\n%s", got)
	}

	old := k8s.AppEvent{Time: now.Add(-time.Hour), Type: "warning"}
	if got := selectEvents([]k8s.AppEvent{old, started, crash}, "warning", now.Add(-time.Minute)); len(got) != 1 || got[0].ID != crash.ID {
		t.Errorf("got %+v", got)
	}
}
