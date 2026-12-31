package database

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// HealthCheckRow represents a single health check result
type HealthCheckRow struct {
	ID           int64
	AppID        int64
	Endpoint     string
	Method       string
	Status       string // healthy, unhealthy, timeout, error
	StatusCode   *int
	ResponseTime *int // milliseconds
	ErrorMessage string
	CheckedAt    time.Time
}

// HealthSummary represents aggregated health check data for an app
type HealthSummary struct {
	AppName          string
	TotalChecks      int64
	HealthyChecks    int64
	UnhealthyChecks  int64
	LastCheckStatus  string
	LastCheckTime    time.Time
	AvgResponseTime  float64
	HealthPercentage float64
}

// AlertRow represents an alert record
type AlertRow struct {
	ID             int64
	AppID          int64
	AlertType      string
	Threshold      float64
	CurrentValue   float64
	Severity       string
	Status         string
	Message        string
	CreatedAt      time.Time
	ResolvedAt     *time.Time
	AcknowledgedAt *time.Time
}

// SaveHealthCheck stores a health check result
func (db *DB) SaveHealthCheck(appName, endpoint, method, status string, statusCode, responseTime *int, errorMessage string) error {
	appID, err := db.GetOrCreateApp(appName)
	if err != nil {
		return fmt.Errorf("failed to get/create app: %w", err)
	}

	query := `
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, error_message)
		VALUES (?, ?, ?, ?, ?, ?, ?)`

	_, err = db.conn.Exec(query, appID, endpoint, method, status, statusCode, responseTime, errorMessage)
	if err != nil {
		return fmt.Errorf("failed to save health check: %w", err)
	}

	return nil
}

// GetLatestHealthCheck retrieves the most recent health check for an app
func (db *DB) GetLatestHealthCheck(appName string) (*HealthCheckRow, error) {
	query := `
		SELECT hc.id, hc.app_id, hc.endpoint, hc.method, hc.status,
		       hc.status_code, hc.response_time, hc.error_message, hc.checked_at
		FROM health_checks hc
		JOIN apps a ON hc.app_id = a.id
		WHERE a.name = ?
		ORDER BY hc.id DESC
		LIMIT 1`

	var hc HealthCheckRow
	var statusCode sql.NullInt64
	var responseTime sql.NullInt64
	var errorMessage sql.NullString

	err := db.conn.QueryRow(query, appName).Scan(
		&hc.ID,
		&hc.AppID,
		&hc.Endpoint,
		&hc.Method,
		&hc.Status,
		&statusCode,
		&responseTime,
		&errorMessage,
		&hc.CheckedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("no health checks found for app %s", appName)
		}
		return nil, fmt.Errorf("failed to get latest health check: %w", err)
	}

	if statusCode.Valid {
		sc := int(statusCode.Int64)
		hc.StatusCode = &sc
	}
	if responseTime.Valid {
		rt := int(responseTime.Int64)
		hc.ResponseTime = &rt
	}
	if errorMessage.Valid {
		hc.ErrorMessage = errorMessage.String
	}

	return &hc, nil
}

// GetHealthSummary retrieves aggregated health check data for an app
func (db *DB) GetHealthSummary(appName string, since time.Duration) (*HealthSummary, error) {
	query := `
		SELECT
			a.name,
			COUNT(hc.id) as total_checks,
			COUNT(CASE WHEN hc.status = 'healthy' THEN 1 END) as healthy_checks,
			COUNT(CASE WHEN hc.status != 'healthy' THEN 1 END) as unhealthy_checks,
			COALESCE(AVG(hc.response_time), 0) as avg_response_time
		FROM apps a
		LEFT JOIN health_checks hc ON a.id = hc.app_id
			AND hc.checked_at > datetime('now', ?)
		WHERE a.name = ?
		GROUP BY a.id, a.name`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))

	var summary HealthSummary
	err := db.conn.QueryRow(query, sinceStr, appName).Scan(
		&summary.AppName,
		&summary.TotalChecks,
		&summary.HealthyChecks,
		&summary.UnhealthyChecks,
		&summary.AvgResponseTime,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("app %s not found", appName)
		}
		return nil, fmt.Errorf("failed to get health summary: %w", err)
	}

	// Calculate health percentage
	if summary.TotalChecks > 0 {
		summary.HealthPercentage = (float64(summary.HealthyChecks) / float64(summary.TotalChecks)) * 100
	}

	// Get latest check status and time
	latestCheck, err := db.GetLatestHealthCheck(appName)
	if err == nil {
		summary.LastCheckStatus = latestCheck.Status
		summary.LastCheckTime = latestCheck.CheckedAt
	}

	return &summary, nil
}

// GetHealthSummaryForAllApps retrieves health summaries for all apps
func (db *DB) GetHealthSummaryForAllApps(since time.Duration) ([]HealthSummary, error) {
	query := `
		SELECT
			a.name,
			COUNT(hc.id) as total_checks,
			COUNT(CASE WHEN hc.status = 'healthy' THEN 1 END) as healthy_checks,
			COUNT(CASE WHEN hc.status != 'healthy' THEN 1 END) as unhealthy_checks,
			COALESCE(AVG(hc.response_time), 0) as avg_response_time
		FROM apps a
		LEFT JOIN health_checks hc ON a.id = hc.app_id
			AND hc.checked_at > datetime('now', ?)
		GROUP BY a.id, a.name
		ORDER BY a.name`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))
	rows, err := db.conn.Query(query, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("failed to query health summaries: %w", err)
	}
	defer rows.Close()

	var summaries []HealthSummary
	for rows.Next() {
		var summary HealthSummary
		err := rows.Scan(
			&summary.AppName,
			&summary.TotalChecks,
			&summary.HealthyChecks,
			&summary.UnhealthyChecks,
			&summary.AvgResponseTime,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan health summary row: %w", err)
		}

		// Calculate health percentage
		if summary.TotalChecks > 0 {
			summary.HealthPercentage = (float64(summary.HealthyChecks) / float64(summary.TotalChecks)) * 100
		}

		// Get latest check status and time for this app
		latestCheck, err := db.GetLatestHealthCheck(summary.AppName)
		if err == nil {
			summary.LastCheckStatus = latestCheck.Status
			summary.LastCheckTime = latestCheck.CheckedAt
		}

		summaries = append(summaries, summary)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating health summary rows: %w", err)
	}

	return summaries, nil
}

// SaveAlert creates a new alert
func (db *DB) SaveAlert(appName, alertType string, threshold, currentValue float64, severity, message string) error {
	appID, err := db.GetOrCreateApp(appName)
	if err != nil {
		return fmt.Errorf("failed to get/create app: %w", err)
	}

	query := `
		INSERT INTO alerts (app_id, alert_type, threshold, current_value, severity, status, message)
		VALUES (?, ?, ?, ?, ?, 'active', ?)`

	_, err = db.conn.Exec(query, appID, alertType, threshold, currentValue, severity, message)
	if err != nil {
		return fmt.Errorf("failed to save alert: %w", err)
	}

	return nil
}

// GetActiveAlerts retrieves all active alerts
func (db *DB) GetActiveAlerts() ([]AlertRow, error) {
	query := `
		SELECT id, app_id, alert_type, threshold, current_value, severity, status, message, created_at
		FROM alerts
		WHERE status = 'active'
		ORDER BY
			CASE severity
				WHEN 'critical' THEN 1
				WHEN 'warning' THEN 2
				WHEN 'info' THEN 3
			END,
			created_at DESC`

	rows, err := db.conn.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to query active alerts: %w", err)
	}
	defer rows.Close()

	var alerts []AlertRow
	for rows.Next() {
		var alert AlertRow
		err := rows.Scan(
			&alert.ID,
			&alert.AppID,
			&alert.AlertType,
			&alert.Threshold,
			&alert.CurrentValue,
			&alert.Severity,
			&alert.Status,
			&alert.Message,
			&alert.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan alert row: %w", err)
		}

		alerts = append(alerts, alert)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating alert rows: %w", err)
	}

	return alerts, nil
}

// GetActiveAlertsForApp retrieves active alerts for a specific app
func (db *DB) GetActiveAlertsForApp(appName string) ([]AlertRow, error) {
	query := `
		SELECT al.id, al.app_id, al.alert_type, al.threshold, al.current_value,
		       al.severity, al.status, al.message, al.created_at
		FROM alerts al
		JOIN apps a ON al.app_id = a.id
		WHERE a.name = ? AND al.status = 'active'
		ORDER BY
			CASE al.severity
				WHEN 'critical' THEN 1
				WHEN 'warning' THEN 2
				WHEN 'info' THEN 3
			END,
			al.created_at DESC`

	rows, err := db.conn.Query(query, appName)
	if err != nil {
		return nil, fmt.Errorf("failed to query active alerts: %w", err)
	}
	defer rows.Close()

	var alerts []AlertRow
	for rows.Next() {
		var alert AlertRow
		err := rows.Scan(
			&alert.ID,
			&alert.AppID,
			&alert.AlertType,
			&alert.Threshold,
			&alert.CurrentValue,
			&alert.Severity,
			&alert.Status,
			&alert.Message,
			&alert.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan alert row: %w", err)
		}

		alerts = append(alerts, alert)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating alert rows: %w", err)
	}

	return alerts, nil
}

// ResolveAlert marks an alert as resolved
func (db *DB) ResolveAlert(alertID int64) error {
	query := `
		UPDATE alerts
		SET status = 'resolved', resolved_at = CURRENT_TIMESTAMP
		WHERE id = ? AND status = 'active'`

	result, err := db.conn.Exec(query, alertID)
	if err != nil {
		return fmt.Errorf("failed to resolve alert: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("active alert %d not found", alertID)
	}

	return nil
}

// AcknowledgeAlert marks an alert as acknowledged
func (db *DB) AcknowledgeAlert(alertID int64) error {
	query := `
		UPDATE alerts
		SET acknowledged_at = CURRENT_TIMESTAMP
		WHERE id = ?`

	result, err := db.conn.Exec(query, alertID)
	if err != nil {
		return fmt.Errorf("failed to acknowledge alert: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("alert %d not found", alertID)
	}

	return nil
}

// CountActiveAlertsForApp returns the number of active alerts for an app
func (db *DB) CountActiveAlertsForApp(appName string) (int64, error) {
	query := `
		SELECT COUNT(*)
		FROM alerts al
		JOIN apps a ON al.app_id = a.id
		WHERE a.name = ? AND al.status = 'active'`

	var count int64
	err := db.conn.QueryRow(query, appName).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count active alerts: %w", err)
	}

	return count, nil
}

// GetHealthCheckHistory retrieves health check history for an app
func (db *DB) GetHealthCheckHistory(appName string, since time.Duration) ([]HealthCheckRow, error) {
	query := `
		SELECT hc.id, hc.app_id, hc.endpoint, hc.method, hc.status,
		       hc.status_code, hc.response_time, hc.error_message, hc.checked_at
		FROM health_checks hc
		JOIN apps a ON hc.app_id = a.id
		WHERE a.name = ? AND hc.checked_at > datetime('now', ?)
		ORDER BY hc.id DESC`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))
	rows, err := db.conn.Query(query, appName, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("failed to query health check history: %w", err)
	}
	defer rows.Close()

	var checks []HealthCheckRow
	for rows.Next() {
		var hc HealthCheckRow
		var statusCode sql.NullInt64
		var responseTime sql.NullInt64
		var errorMessage sql.NullString

		err := rows.Scan(
			&hc.ID,
			&hc.AppID,
			&hc.Endpoint,
			&hc.Method,
			&hc.Status,
			&statusCode,
			&responseTime,
			&errorMessage,
			&hc.CheckedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan health check row: %w", err)
		}

		if statusCode.Valid {
			sc := int(statusCode.Int64)
			hc.StatusCode = &sc
		}
		if responseTime.Valid {
			rt := int(responseTime.Int64)
			hc.ResponseTime = &rt
		}
		if errorMessage.Valid {
			hc.ErrorMessage = errorMessage.String
		}

		checks = append(checks, hc)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating health check rows: %w", err)
	}

	return checks, nil
}

// CleanupOldHealthChecks removes health checks older than the specified duration
func (db *DB) CleanupOldHealthChecks(olderThan time.Duration) (int64, error) {
	query := `DELETE FROM health_checks WHERE checked_at < datetime('now', ?)`

	sinceStr := fmt.Sprintf("-%d seconds", int(olderThan.Seconds()))
	result, err := db.conn.Exec(query, sinceStr)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup old health checks: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}

	return rowsAffected, nil
}
