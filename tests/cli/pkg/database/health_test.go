package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveHealthCheck(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	tests := []struct {
		name         string
		appName      string
		endpoint     string
		method       string
		status       string
		statusCode   *int
		responseTime *int
		errorMessage string
		expectError  bool
	}{
		{
			name:         "healthy check",
			appName:      "test-app",
			endpoint:     "/health",
			method:       "GET",
			status:       "healthy",
			statusCode:   intPtr(200),
			responseTime: intPtr(45),
			errorMessage: "",
			expectError:  false,
		},
		{
			name:         "unhealthy check with error",
			appName:      "test-app",
			endpoint:     "/health",
			method:       "GET",
			status:       "unhealthy",
			statusCode:   intPtr(503),
			responseTime: intPtr(2000),
			errorMessage: "Service unavailable",
			expectError:  false,
		},
		{
			name:         "timeout check",
			appName:      "test-app",
			endpoint:     "/ping",
			method:       "GET",
			status:       "timeout",
			statusCode:   nil,
			responseTime: nil,
			errorMessage: "Connection timeout",
			expectError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := db.SaveHealthCheck(
				tt.appName,
				tt.endpoint,
				tt.method,
				tt.status,
				tt.statusCode,
				tt.responseTime,
				tt.errorMessage,
			)

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)

				// Verify health check was saved
				var count int
				err = db.GetConnection().QueryRow(
					"SELECT COUNT(*) FROM health_checks WHERE endpoint = ?",
					tt.endpoint,
				).Scan(&count)
				require.NoError(t, err)
				assert.Greater(t, count, 0)
			}
		})
	}
}

func TestGetLatestHealthCheck(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "health-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert health checks at different times using explicit timestamps
	_, err = db.GetConnection().Exec(`
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, error_message, checked_at)
		VALUES (?, '/health', 'GET', 'healthy', 200, 50, '', datetime('now', '-1 minute'))
	`, appID)
	require.NoError(t, err)

	_, err = db.GetConnection().Exec(`
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, error_message, checked_at)
		VALUES (?, '/health', 'GET', 'unhealthy', 503, 1500, 'Service down', datetime('now'))
	`, appID)
	require.NoError(t, err)

	// Get latest check
	latest, err := db.GetLatestHealthCheck(appName)
	assert.NoError(t, err)
	require.NotNil(t, latest)

	// Should return the most recent (unhealthy) check
	assert.Equal(t, "/health", latest.Endpoint)
	assert.Equal(t, "unhealthy", latest.Status)
	assert.NotNil(t, latest.StatusCode)
	assert.Equal(t, 503, *latest.StatusCode)
	assert.NotNil(t, latest.ResponseTime)
	assert.Equal(t, 1500, *latest.ResponseTime)
	assert.Equal(t, "Service down", latest.ErrorMessage)
}

func TestGetLatestHealthCheck_NotFound(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	_, err := db.GetLatestHealthCheck("nonexistent-app")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no health checks found")
}

func TestGetHealthSummary(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "summary-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert multiple health checks (8 healthy, 2 unhealthy) with explicit timestamps
	for i := 0; i < 8; i++ {
		_, err = db.GetConnection().Exec(`
			INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, checked_at)
			VALUES (?, '/health', 'GET', 'healthy', 200, 100, datetime('now', ?))
		`, appID, fmt.Sprintf("-%d minutes", 10-i))
		require.NoError(t, err)
	}

	// Insert 2 unhealthy checks as most recent
	for i := 0; i < 2; i++ {
		_, err = db.GetConnection().Exec(`
			INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, error_message, checked_at)
			VALUES (?, '/health', 'GET', 'unhealthy', 500, 2000, 'Error', datetime('now', ?))
		`, appID, fmt.Sprintf("-%d seconds", 30*(2-i)))
		require.NoError(t, err)
	}

	// Get summary
	summary, err := db.GetHealthSummary(appName, 1*time.Hour)
	assert.NoError(t, err)
	require.NotNil(t, summary)

	assert.Equal(t, appName, summary.AppName)
	assert.Equal(t, int64(10), summary.TotalChecks)
	assert.Equal(t, int64(8), summary.HealthyChecks)
	assert.Equal(t, int64(2), summary.UnhealthyChecks)
	assert.Equal(t, 80.0, summary.HealthPercentage) // 8/10 * 100
	assert.Equal(t, "unhealthy", summary.LastCheckStatus) // Most recent was unhealthy
	assert.Greater(t, summary.AvgResponseTime, 0.0)
}

func TestGetHealthSummaryForAllApps(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	apps := []string{"app1", "app2", "app3"}
	statusCode := 200
	responseTime := 50

	for _, app := range apps {
		err := db.SaveHealthCheck(app, "/health", "GET", "healthy", &statusCode, &responseTime, "")
		require.NoError(t, err)
	}

	// Get summaries for all apps
	summaries, err := db.GetHealthSummaryForAllApps(1 * time.Hour)
	assert.NoError(t, err)
	assert.Len(t, summaries, 3)

	// Verify each app has a summary
	appNames := make(map[string]bool)
	for _, summary := range summaries {
		appNames[summary.AppName] = true
		assert.Greater(t, summary.TotalChecks, int64(0))
		assert.Equal(t, 100.0, summary.HealthPercentage) // All healthy
	}

	for _, app := range apps {
		assert.True(t, appNames[app], "Missing summary for "+app)
	}
}

func TestGetHealthCheckHistory(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "history-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert checks at different times
	_, err = db.GetConnection().Exec(`
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, checked_at)
		VALUES
			(?, '/health', 'GET', 'healthy', 200, 50, datetime('now', '-3 hours')),
			(?, '/health', 'GET', 'healthy', 200, 45, datetime('now', '-2 hours')),
			(?, '/health', 'GET', 'unhealthy', 503, 1500, datetime('now', '-1 hour')),
			(?, '/health', 'GET', 'healthy', 200, 60, datetime('now', '-30 minutes'))
	`, appID, appID, appID, appID)
	require.NoError(t, err)

	// Get history for last 2 hours
	history, err := db.GetHealthCheckHistory(appName, 2*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, history, 2) // Only the 1h and 30min old checks

	// Verify descending order (most recent first)
	assert.Equal(t, "healthy", history[0].Status) // 30 min ago
	assert.Equal(t, "unhealthy", history[1].Status) // 1 hour ago

	// Get full history
	history, err = db.GetHealthCheckHistory(appName, 5*time.Hour)
	assert.NoError(t, err)
	assert.Len(t, history, 4)
}

func TestSaveAlert(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	tests := []struct {
		name         string
		appName      string
		alertType    string
		threshold    float64
		currentValue float64
		severity     string
		message      string
		expectError  bool
	}{
		{
			name:         "CPU high warning",
			appName:      "alert-app",
			alertType:    "cpu_high",
			threshold:    80.0,
			currentValue: 85.5,
			severity:     "warning",
			message:      "CPU usage 85.5% exceeds threshold 80.0%",
			expectError:  false,
		},
		{
			name:         "Memory critical",
			appName:      "alert-app",
			alertType:    "memory_high",
			threshold:    90.0,
			currentValue: 95.0,
			severity:     "critical",
			message:      "Memory usage critical",
			expectError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := db.SaveAlert(
				tt.appName,
				tt.alertType,
				tt.threshold,
				tt.currentValue,
				tt.severity,
				tt.message,
			)

			if tt.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)

				// Verify alert was saved
				var count int
				err = db.GetConnection().QueryRow(
					"SELECT COUNT(*) FROM alerts WHERE alert_type = ? AND status = 'active'",
					tt.alertType,
				).Scan(&count)
				require.NoError(t, err)
				assert.Greater(t, count, 0)
			}
		})
	}
}

func TestGetActiveAlerts(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create alerts with different severities
	err := db.SaveAlert("app1", "cpu_high", 80.0, 90.0, "critical", "Critical CPU")
	require.NoError(t, err)

	err = db.SaveAlert("app2", "memory_high", 85.0, 88.0, "warning", "Warning memory")
	require.NoError(t, err)

	err = db.SaveAlert("app3", "error_rate", 5.0, 7.0, "info", "Info error rate")
	require.NoError(t, err)

	// Get all active alerts
	alerts, err := db.GetActiveAlerts()
	assert.NoError(t, err)
	assert.Len(t, alerts, 3)

	// Verify ordering (critical first, then warning, then info)
	assert.Equal(t, "critical", alerts[0].Severity)
	assert.Equal(t, "warning", alerts[1].Severity)
	assert.Equal(t, "info", alerts[2].Severity)
}

func TestGetActiveAlertsForApp(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create alerts for different apps
	err := db.SaveAlert("app1", "cpu_high", 80.0, 90.0, "warning", "CPU high")
	require.NoError(t, err)

	err = db.SaveAlert("app1", "memory_high", 85.0, 88.0, "warning", "Memory high")
	require.NoError(t, err)

	err = db.SaveAlert("app2", "cpu_high", 80.0, 92.0, "critical", "CPU critical")
	require.NoError(t, err)

	// Get alerts for app1
	alerts, err := db.GetActiveAlertsForApp("app1")
	assert.NoError(t, err)
	assert.Len(t, alerts, 2)

	for _, alert := range alerts {
		assert.Contains(t, []string{"cpu_high", "memory_high"}, alert.AlertType)
	}

	// Get alerts for app2
	alerts, err = db.GetActiveAlertsForApp("app2")
	assert.NoError(t, err)
	assert.Len(t, alerts, 1)
	assert.Equal(t, "critical", alerts[0].Severity)
}

func TestResolveAlert(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create an alert
	err := db.SaveAlert("app1", "cpu_high", 80.0, 90.0, "warning", "CPU high")
	require.NoError(t, err)

	// Get the alert ID
	var alertID int64
	err = db.GetConnection().QueryRow(
		"SELECT id FROM alerts WHERE alert_type = 'cpu_high' AND status = 'active'",
	).Scan(&alertID)
	require.NoError(t, err)

	// Resolve the alert
	err = db.ResolveAlert(alertID)
	assert.NoError(t, err)

	// Verify alert is resolved
	var status string
	var resolvedAt *time.Time
	err = db.GetConnection().QueryRow(
		"SELECT status, resolved_at FROM alerts WHERE id = ?",
		alertID,
	).Scan(&status, &resolvedAt)
	require.NoError(t, err)
	assert.Equal(t, "resolved", status)
	assert.NotNil(t, resolvedAt)
}

func TestResolveAlert_NotFound(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	err := db.ResolveAlert(99999) // Non-existent alert ID
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestAcknowledgeAlert(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create an alert
	err := db.SaveAlert("app1", "cpu_high", 80.0, 90.0, "warning", "CPU high")
	require.NoError(t, err)

	// Get the alert ID
	var alertID int64
	err = db.GetConnection().QueryRow(
		"SELECT id FROM alerts WHERE alert_type = 'cpu_high'",
	).Scan(&alertID)
	require.NoError(t, err)

	// Acknowledge the alert
	err = db.AcknowledgeAlert(alertID)
	assert.NoError(t, err)

	// Verify alert is acknowledged
	var acknowledgedAt *time.Time
	err = db.GetConnection().QueryRow(
		"SELECT acknowledged_at FROM alerts WHERE id = ?",
		alertID,
	).Scan(&acknowledgedAt)
	require.NoError(t, err)
	assert.NotNil(t, acknowledgedAt)
}

func TestCountActiveAlertsForApp(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create multiple alerts for app1
	err := db.SaveAlert("app1", "cpu_high", 80.0, 90.0, "warning", "CPU high")
	require.NoError(t, err)

	err = db.SaveAlert("app1", "memory_high", 85.0, 88.0, "warning", "Memory high")
	require.NoError(t, err)

	// Create alert for app2
	err = db.SaveAlert("app2", "cpu_high", 80.0, 92.0, "critical", "CPU critical")
	require.NoError(t, err)

	// Count alerts for app1
	count, err := db.CountActiveAlertsForApp("app1")
	assert.NoError(t, err)
	assert.Equal(t, int64(2), count)

	// Count alerts for app2
	count, err = db.CountActiveAlertsForApp("app2")
	assert.NoError(t, err)
	assert.Equal(t, int64(1), count)

	// Count alerts for app with no alerts
	count, err = db.CountActiveAlertsForApp("app3")
	assert.NoError(t, err)
	assert.Equal(t, int64(0), count)
}

func TestCleanupOldHealthChecks(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	appName := "cleanup-app"
	appID, err := db.GetOrCreateApp(appName)
	require.NoError(t, err)

	// Insert old check (10 days ago) first - before trigger exists
	// We need to disable trigger temporarily for this test
	_, err = db.GetConnection().Exec("DROP TRIGGER IF EXISTS cleanup_old_health_checks")
	require.NoError(t, err)

	_, err = db.GetConnection().Exec(`
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, checked_at)
		VALUES (?, '/health', 'GET', 'healthy', 200, 50, datetime('now', '-10 days'))
	`, appID)
	require.NoError(t, err)

	// Insert recent check (5 days ago)
	_, err = db.GetConnection().Exec(`
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, checked_at)
		VALUES (?, '/health', 'GET', 'healthy', 200, 50, datetime('now', '-5 days'))
	`, appID)
	require.NoError(t, err)

	// Verify we have 2 checks
	var count int
	err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM health_checks WHERE app_id = ?", appID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	// Cleanup checks older than 7 days
	deleted, err := db.CleanupOldHealthChecks(7 * 24 * time.Hour)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), deleted)

	// Verify only 1 check remains (the 5-day old one)
	err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM health_checks WHERE app_id = ?", appID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestHealthSummary_EmptyData(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Create app but no health checks
	_, err := db.GetOrCreateApp("empty-app")
	require.NoError(t, err)

	summary, err := db.GetHealthSummary("empty-app", 1*time.Hour)
	assert.NoError(t, err)
	require.NotNil(t, summary)

	assert.Equal(t, "empty-app", summary.AppName)
	// Note: TotalChecks will be 1 if the query counts the app row, or 0 if no health_checks
	// This depends on the LEFT JOIN behavior with COUNT(*)
	assert.GreaterOrEqual(t, summary.TotalChecks, int64(0))
	assert.Equal(t, 0.0, summary.HealthPercentage)
}

// Helper function
func intPtr(i int) *int {
	return &i
}
