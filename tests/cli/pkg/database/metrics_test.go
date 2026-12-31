package database

import (
	"database/sql"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestSaveMetric(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	tests := []struct {
		name        string
		appName     string
		metricType  string
		value       float64
		unit        string
		podName     string
		expectError bool
	}{
		{
			name:        "save CPU metric",
			appName:     "test-app",
			metricType:  "cpu",
			value:       75.5,
			unit:        "percentage",
			podName:     "test-app-pod-1",
			expectError: false,
		},
		{
			name:        "save memory metric",
			appName:     "test-app",
			metricType:  "memory",
			value:       512.0,
			unit:        "megabytes",
			podName:     "test-app-pod-1",
			expectError: false,
		},
		{
			name:        "save metric without pod name",
			appName:     "test-app",
			metricType:  "pods",
			value:       3.0,
			unit:        "count",
			podName:     "",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := db.SaveMetric(tt.appName, tt.metricType, tt.value, tt.unit, tt.podName)

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)

				// Verify metric was saved
				var count int
				err = db.GetConnection().QueryRow(
					"SELECT COUNT(*) FROM metrics WHERE metric_type = ?",
					tt.metricType,
				).Scan(&count)
				require.NoError(t, err)
				assert.Greater(t, count, 0)
			}
		})
	}
}

func TestSaveMetrics(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create app first
	appID, err := db.GetOrCreateApp("batch-app")
	require.NoError(t, err)

	metrics := []database.MetricRow{
		{
			AppID:      appID,
			MetricType: "cpu",
			Value:      45.0,
			Unit:       "percentage",
			PodName:    "pod-1",
		},
		{
			AppID:      appID,
			MetricType: "memory",
			Value:      256.0,
			Unit:       "megabytes",
			PodName:    "pod-1",
		},
		{
			AppID:      appID,
			MetricType: "cpu",
			Value:      67.5,
			Unit:       "percentage",
			PodName:    "pod-2",
		},
	}

	err = db.SaveMetrics(metrics)
	assert.NoError(t, err)

	// Verify all metrics were saved
	var count int
	err = db.GetConnection().QueryRow(
		"SELECT COUNT(*) FROM metrics WHERE app_id = ?",
		appID,
	).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
}

func TestGetMetricsForApp(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Setup test data
	appName := "metrics-test-app"
	err := db.SaveMetric(appName, "cpu", 50.0, "percentage", "pod-1")
	require.NoError(t, err)
	err = db.SaveMetric(appName, "memory", 128.0, "megabytes", "pod-1")
	require.NoError(t, err)

	// Test retrieval
	metrics, err := db.GetMetricsForApp(appName, 1*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, metrics, 2)

	// Verify metrics content
	cpuFound := false
	memoryFound := false
	for _, m := range metrics {
		if m.MetricType == "cpu" {
			cpuFound = true
			assert.Equal(t, 50.0, m.Value)
			assert.Equal(t, "percentage", m.Unit)
		}
		if m.MetricType == "memory" {
			memoryFound = true
			assert.Equal(t, 128.0, m.Value)
			assert.Equal(t, "megabytes", m.Unit)
		}
	}
	assert.True(t, cpuFound, "CPU metric not found")
	assert.True(t, memoryFound, "Memory metric not found")
}

func TestGetMetricsSummaryForApp(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "summary-app"

	// Insert multiple metrics
	testData := []struct {
		metricType string
		value      float64
		podName    string
	}{
		{"cpu", 40.0, "pod-1"},
		{"cpu", 60.0, "pod-2"},
		{"cpu", 80.0, "pod-3"},
		{"memory", 100.0, "pod-1"},
		{"memory", 200.0, "pod-2"},
		{"memory", 300.0, "pod-3"},
		{"replicas_ready", 1.0, ""},
		{"replicas_ready", 2.0, ""},
	}

	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)
	now := time.Now().UTC() // one collection
	for _, td := range testData {
		_, err := db.GetConnection().Exec(
			"INSERT INTO metrics (app_id, metric_type, value, pod_name, timestamp) VALUES (?, ?, ?, ?, ?)",
			appID, td.metricType, td.value, td.podName, now)
		require.NoError(t, err)
	}

	// Get summary
	summary, err := db.GetMetricsSummaryForApp(appName, 1*time.Hour)
	assert.NoError(t, err)
	require.NotNil(t, summary)

	// Verify aggregations
	assert.Equal(t, appName, summary.AppName)
	assert.Equal(t, 180.0, summary.AvgCPU) // 40+60+80: the pods are added up
	assert.Equal(t, 180.0, summary.MaxCPU)
	assert.Equal(t, 600.0, summary.AvgMemory) // 100+200+300
	assert.Equal(t, 600.0, summary.MaxMemory)
	assert.Equal(t, int64(2), summary.PodCount) // the last collection
	assert.Equal(t, int64(8), summary.DataPoints)
}

func TestGetMetricsSummaryForAllApps(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create metrics for multiple apps
	apps := []string{"app1", "app2", "app3"}
	for _, app := range apps {
		err := db.SaveMetric(app, "cpu", 50.0, "percentage", "pod-1")
		require.NoError(t, err)
		err = db.SaveMetric(app, "memory", 100.0, "megabytes", "pod-1")
		require.NoError(t, err)
	}

	// Get summaries for all apps
	summaries, err := db.GetMetricsSummaryForAllApps(1 * time.Hour)
	assert.NoError(t, err)
	assert.Len(t, summaries, 3)

	// Verify each app has a summary
	appNames := make(map[string]bool)
	for _, summary := range summaries {
		appNames[summary.AppName] = true
		assert.Greater(t, summary.DataPoints, int64(0))
	}

	for _, app := range apps {
		assert.True(t, appNames[app], "Missing summary for "+app)
	}
}

func TestGetLatestMetricValue(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "latest-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert metrics with explicit timestamps to ensure ordering
	_, err = db.GetConnection().Exec(`
		INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
		VALUES
			(?, 'cpu', 30.0, 'percentage', 'pod-1', datetime('now', '-3 minutes')),
			(?, 'cpu', 50.0, 'percentage', 'pod-1', datetime('now', '-2 minutes')),
			(?, 'cpu', 70.0, 'percentage', 'pod-1', datetime('now', '-1 minute'))
	`, appID, appID, appID)
	require.NoError(t, err)

	// Get latest value (should be 70.0 from 1 minute ago)
	value, err := db.GetLatestMetricValue(appName, "cpu")
	assert.NoError(t, err)
	assert.Equal(t, 70.0, value)
}

func TestGetLatestMetricValue_NotFound(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	_, err := db.GetLatestMetricValue("nonexistent-app", "cpu")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no metrics found")
}

func TestGetMetricStats(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "stats-app"

	// Insert varied metrics
	values := []float64{10.0, 20.0, 30.0, 40.0, 50.0}
	for _, v := range values {
		err := db.SaveMetric(appName, "cpu", v, "percentage", "pod-1")
		require.NoError(t, err)
	}

	// Get stats
	stats, err := db.GetMetricStats(appName, "cpu", 1*time.Hour)
	assert.NoError(t, err)
	require.NotNil(t, stats)

	assert.Equal(t, "cpu", stats.MetricType)
	assert.Equal(t, 30.0, stats.AvgValue) // (10+20+30+40+50)/5
	assert.Equal(t, 50.0, stats.MaxValue)
	assert.Equal(t, 10.0, stats.MinValue)
	assert.Equal(t, int64(5), stats.Count)
}

func TestGetMetricStats_NoData(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	_, err := db.GetMetricStats("empty-app", "cpu", 1*time.Hour)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no metrics found")
}

func TestCleanupOldMetrics(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "cleanup-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Disable trigger temporarily to test manual cleanup
	_, err = db.GetConnection().Exec("DROP TRIGGER IF EXISTS cleanup_old_metrics")
	require.NoError(t, err)

	// Insert old metric (10 days ago)
	_, err = db.GetConnection().Exec(`
		INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
		VALUES (?, 'cpu', 25.0, 'percentage', 'pod-1', datetime('now', '-10 days'))
	`, appID)
	require.NoError(t, err)

	// Insert recent metric (5 days ago)
	_, err = db.GetConnection().Exec(`
		INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
		VALUES (?, 'cpu', 50.0, 'percentage', 'pod-1', datetime('now', '-5 days'))
	`, appID)
	require.NoError(t, err)

	// Verify we have 2 metrics
	var count int
	err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM metrics WHERE app_id = ?", appID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	// Cleanup metrics older than 7 days
	deleted, err := db.CleanupOldMetrics(7 * 24 * time.Hour)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	// Verify only 1 metric remains (the 5-day old one)
	err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM metrics WHERE app_id = ?", appID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestGetMetricsForApp_TimePeriodFiltering(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "period-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert metrics at different times
	_, err = db.GetConnection().Exec(`
		INSERT INTO metrics (app_id, metric_type, value, unit, timestamp)
		VALUES
			(?, 'cpu', 30.0, 'percentage', datetime('now', '-3 hours')),
			(?, 'cpu', 40.0, 'percentage', datetime('now', '-2 hours')),
			(?, 'cpu', 50.0, 'percentage', datetime('now', '-30 minutes'))
	`, appID, appID, appID)
	require.NoError(t, err)

	// Get metrics from last 1 hour
	metrics, err := db.GetMetricsForApp(appName, 1*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, metrics, 1) // Only the 30-minute old metric

	// Get metrics from last 3 hours
	metrics, err = db.GetMetricsForApp(appName, 3*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, metrics, 2) // 2 hours and 30 minutes old metrics

	// Get metrics from last 5 hours
	metrics, err = db.GetMetricsForApp(appName, 5*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, metrics, 3) // All metrics
}

func TestSaveMetrics_EmptySlice(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	err := db.SaveMetrics([]database.MetricRow{})
	assert.NoError(t, err) // Should not error on empty slice
}

func TestSaveMetrics_Transaction(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appID, err := db.GetOrCreateApp("transaction-app")
	require.NoError(t, err)

	// Create metrics with one invalid entry (negative app_id to force error)
	metrics := []database.MetricRow{
		{AppID: appID, MetricType: "cpu", Value: 50.0, Unit: "percentage"},
		{AppID: -999, MetricType: "memory", Value: 100.0, Unit: "megabytes"}, // Invalid
	}

	err = db.SaveMetrics(metrics)
	assert.Error(t, err) // Transaction should fail

	// Verify no metrics were saved (rollback)
	var count int
	err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM metrics WHERE app_id = ?", appID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 0, count, "Metrics should be rolled back on error")
}

// Helper function to setup test database
func setupTestDB(t *testing.T) *database.DB {
	// Create in-memory database
	conn, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)

	// Enable foreign keys
	_, err = conn.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	// Read and execute schema
	schema, err := database.ReadSchema()
	require.NoError(t, err)

	_, err = conn.Exec(schema)
	require.NoError(t, err)

	// Create DB wrapper
	db, err := database.NewDBWithConnection(conn, ":memory:")
	require.NoError(t, err)

	return db
}
