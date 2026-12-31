package database

import (
	"fmt"
	"strings"
	"time"
)

// AppAlert is an alert with the name of its app.
type AppAlert struct {
	AlertRow
	AppName string
}

// GetAlerts returns alerts, the most serious active ones first. An empty name means every app.
func (db *DB) GetAlerts(appName string, activeOnly bool) ([]AppAlert, error) {
	if appName != "" {
		var known bool
		if err := db.conn.QueryRow("SELECT EXISTS (SELECT 1 FROM apps WHERE name = ?)", appName).Scan(&known); err != nil {
			return nil, err
		}
		if !known {
			return nil, fmt.Errorf("no app named %s was deployed from this machine", appName)
		}
	}
	rows, err := db.conn.Query(`
		SELECT al.id, al.app_id, a.name, al.alert_type, al.threshold, al.current_value, al.severity,
		       al.status, al.message,
		       CAST(al.created_at AS TEXT), CAST(al.resolved_at AS TEXT), CAST(al.acknowledged_at AS TEXT)
		FROM alerts al
		JOIN apps a ON al.app_id = a.id
		WHERE (? = '' OR a.name = ?) AND (NOT ? OR al.status = 'active')
		ORDER BY al.status = 'active' DESC,
			CASE al.severity WHEN 'critical' THEN 1 WHEN 'warning' THEN 2 ELSE 3 END,
			al.id DESC`, appName, appName, activeOnly)
	if err != nil {
		return nil, fmt.Errorf("failed to read alerts: %w", err)
	}
	defer rows.Close()

	var alerts []AppAlert
	for rows.Next() {
		var a AppAlert
		var created string
		var resolved, acknowledged *string
		if err := rows.Scan(&a.ID, &a.AppID, &a.AppName, &a.AlertType, &a.Threshold, &a.CurrentValue, &a.Severity,
			&a.Status, &a.Message, &created, &resolved, &acknowledged); err != nil {
			return nil, fmt.Errorf("failed to read an alert: %w", err)
		}
		if a.CreatedAt, err = ParseDate(created); err != nil {
			return nil, err
		}
		if a.ResolvedAt, err = parseOptionalDate(resolved); err != nil {
			return nil, err
		}
		if a.AcknowledgedAt, err = parseOptionalDate(acknowledged); err != nil {
			return nil, err
		}
		alerts = append(alerts, a)
	}
	return alerts, rows.Err()
}

// ParseDate reads the dates of SQLite, and those that older versions stored in local time, such as
// "2026-01-15 14:30:00.5 +0530 +0530 m=+0.1": the driver cannot read every time zone back.
func ParseDate(text string) (time.Time, error) {
	if date, err := time.Parse(time.RFC3339, text); err == nil {
		return date, nil
	}
	fields := strings.Fields(text)
	if len(fields) == 2 {
		return time.Parse("2006-01-02 15:04:05", text)
	}
	if len(fields) < 3 {
		return time.Time{}, fmt.Errorf("unknown date %q in the database", text)
	}
	return time.Parse("2006-01-02 15:04:05 -0700", strings.Join(fields[:3], " "))
}

func parseOptionalDate(text *string) (*time.Time, error) {
	if text == nil {
		return nil, nil
	}
	date, err := ParseDate(*text)
	return &date, err
}

// State is the status to show: an active alert can be acknowledged.
func (a AlertRow) State() string {
	if a.Status == "active" && a.AcknowledgedAt != nil {
		return "acknowledged"
	}
	return a.Status
}
