package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shipyard/api/models"
	"github.com/shipyard/cli/pkg/database"
)

// newDashboard returns a database, and a function that reads an answer of the API into a value.
func newDashboard(t *testing.T) (*database.DB, func(path string, status int, into interface{})) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, func(path string, status int, into interface{}) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "localhost"
		response := httptest.NewRecorder()
		newHandler(db, "", nil).ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body)
		}
		if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
}

func insert(t *testing.T, db *database.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.GetConnection().Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func addMetric(t *testing.T, db *database.DB, metric, pod string, value float64, at time.Time) {
	t.Helper()
	insert(t, db, "INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp) VALUES (1, ?, ?, '', ?, ?)",
		metric, value, pod, at.UTC())
}

func addDeployment(t *testing.T, db *database.DB, version, status, config string) {
	t.Helper()
	insert(t, db, `INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status, deployed_at)
		VALUES (1, ?, ?, '', '', ?, '', ?, ?)`, version, "blog:"+version, config, status, time.Now().UTC())
}

func is(value *float64, want float64) bool { return value != nil && *value == want }

func TestEmptyDashboard(t *testing.T) {
	_, get := newDashboard(t)
	for _, path := range []string{"/api/apps", "/api/alerts"} {
		var list []interface{}
		if get(path, 200, &list); list == nil {
			t.Errorf("%s must be an empty list, not null", path)
		}
	}
	var summary models.MonitoringSummary
	get("/api/monitoring/summary", 200, &summary)
	if summary.Apps == nil || summary.RecentDeployments == nil || summary.CPUMillicores != nil {
		t.Errorf("summary: %+v", summary)
	}
	for _, path := range []string{"/api/apps/nope", "/api/apps/nope/metrics", "/api/apps/nope/health"} {
		var answer models.ErrorResponse
		get(path, 404, &answer)
	}
}

func TestAppWithoutMetrics(t *testing.T) {
	db, get := newDashboard(t)
	if _, err := db.GetOrCreateApp("my_blog"); err != nil {
		t.Fatal(err)
	}
	addMetric(t, db, "replicas_ready", "", 2, time.Now().Add(-time.Hour))
	addMetric(t, db, "cpu", "a", 50, time.Now().Add(-time.Hour))

	var app models.AppDetails
	get("/api/apps/my_blog", 200, &app)
	if app.Status != "unknown" || app.Replicas != nil || app.CPUMillicores != nil || app.CollectedAt == nil || app.LastDeployed != nil {
		t.Errorf("old metrics must not describe the present: %+v", app)
	}
	if app.Domains == nil || app.EnvNames == nil || app.Deployments == nil {
		t.Errorf("lists must not be null: %+v", app)
	}
	var health models.HealthResponse
	get("/api/apps/my_blog/health", 200, &health)
	if health.Status != "unknown" || health.LastCheck != nil || health.UptimePercent != nil || health.History == nil {
		t.Errorf("health: %+v", health)
	}
}

func TestAppDetails(t *testing.T) {
	db, get := newDashboard(t)
	if _, err := db.GetOrCreateApp("my_blog"); err != nil {
		t.Fatal(err)
	}
	addDeployment(t, db, "v1", "success", `{"App":{"Port":3000},"Resources":{"CPU":"250m","Memory":"256Mi"},
		"Scaling":{"Min":2,"Max":5,"TargetCPU":60},"Health":{"Liveness":{"Path":"/up"}},"Env":{"B":"secret-value","A":"1"}}`)
	addDeployment(t, db, "v2", "failed", `{"App":{"Port":9999,"Namespace":"other"}}`)
	now := time.Now()
	for _, pod := range []string{"a", "b"} {
		addMetric(t, db, "cpu", pod, 999, now.Add(-time.Minute)) // an older collection does not count
		addMetric(t, db, "cpu", pod, 100, now)
		addMetric(t, db, "memory", pod, 1<<20, now)
	}
	addMetric(t, db, "pods", "", 2, now)
	addMetric(t, db, "replicas_ready", "", 2, now)
	addMetric(t, db, "replicas_desired", "", 3, now)
	// v0.0.57 stored local times: this old collection looks like the newest one
	east := now.Add(-2 * time.Hour).In(time.FixedZone("", 2*3600))
	for metric, value := range map[string]float64{"cpu": 7, "pods": 1, "replicas_ready": 9, "replicas_desired": 9} {
		insert(t, db, "INSERT INTO metrics (app_id, metric_type, value, unit, timestamp) VALUES (1, ?, ?, '', ?)", metric, value, east)
	}

	var raw map[string]interface{}
	get("/api/apps/my_blog", 200, &raw)
	if text, _ := json.Marshal(raw); strings.Contains(string(text), "secret-value") {
		t.Errorf("values of env must stay private: %s", text)
	}
	var app models.AppDetails
	get("/api/apps/my_blog", 200, &app)
	if app.Image != "blog:v1" || app.Port != 3000 || app.Namespace != "my-blog" || app.Scaling.Max != 5 || app.Probes.Liveness != "/up" {
		t.Errorf("must describe the last working deployment: %+v", app)
	}
	if app.Status != "degraded" || !is(app.CPUMillicores, 200) || !is(app.MemoryBytes, 2<<20) {
		t.Errorf("must add up the pods of the last collection: %+v", app)
	}
	if len(app.EnvNames) != 2 || app.EnvNames[0] != "A" || len(app.Deployments) != 2 || app.Deployments[0].Version != "v2" {
		t.Errorf("lists: %+v", app)
	}

	for _, step := range []struct {
		ready, desired float64
		want           string
	}{{3, 3, "running"}, {0, 3, "down"}, {0, 0, "stopped"}} {
		now = now.Add(time.Second)
		addMetric(t, db, "replicas_ready", "", step.ready, now)
		addMetric(t, db, "replicas_desired", "", step.desired, now)
		if get("/api/apps/my_blog", 200, &app); app.Status != step.want {
			t.Errorf("%v of %v: %s, want %s", step.ready, step.desired, app.Status, step.want)
		}
	}
}

func TestStoppedAppUsesNothing(t *testing.T) {
	db, get := newDashboard(t)
	if _, err := db.GetOrCreateApp("123_App"); err != nil {
		t.Fatal(err)
	}
	addDeployment(t, db, "v1", "success", "not json") // must not hide the app
	addMetric(t, db, "pods", "", 1, time.Now().Add(-time.Minute))
	addMetric(t, db, "cpu", "a", 500, time.Now().Add(-time.Minute))
	addMetric(t, db, "pods", "", 0, time.Now())
	addMetric(t, db, "replicas_ready", "", 0, time.Now())
	addMetric(t, db, "replicas_desired", "", 0, time.Now())
	var apps []models.AppSummary
	get("/api/apps", 200, &apps)
	if len(apps) != 1 || apps[0].Status != "stopped" || apps[0].CPUMillicores != nil || apps[0].Namespace != "app-123-app" {
		t.Errorf("apps: %+v", apps)
	}
}

func TestMetricsPoints(t *testing.T) {
	db, get := newDashboard(t)
	if _, err := db.GetOrCreateApp("blog"); err != nil {
		t.Fatal(err)
	}
	// Two collections in the same minute, then a hole
	minute := time.Now().Add(-10 * time.Minute).Truncate(time.Minute)
	for i, value := range []float64{100, 200} {
		at := minute.Add(time.Duration(i*20) * time.Second)
		addMetric(t, db, "cpu", "a", value, at)
		addMetric(t, db, "cpu", "b", value, at)
	}
	for period, count := range map[string]int{"1h": 60, "24h": 96, "7d": 168} {
		var metrics models.MetricsResponse
		get("/api/apps/blog/metrics?period="+period, 200, &metrics)
		if len(metrics.Points) != count || !is(metrics.Summary.CPUMax, 400) || metrics.Summary.MemoryMax != nil {
			t.Errorf("%s: %d points, %+v", period, len(metrics.Points), metrics.Summary)
		}
		filled := 0
		for _, point := range metrics.Points {
			if point.CPUMillicores != nil {
				filled++
				if !is(point.CPUMillicores, 300) || (period == "1h" && !point.Timestamp.Equal(minute)) {
					t.Errorf("%s: %v at %s", period, *point.CPUMillicores, point.Timestamp)
				}
			}
		}
		if filled != 1 {
			t.Errorf("%s: %d points with a value", period, filled)
		}
	}
	var answer models.ErrorResponse
	get("/api/apps/blog/metrics?period=2h", 400, &answer)
}
