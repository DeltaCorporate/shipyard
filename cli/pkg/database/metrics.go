package database

import (
	"database/sql"
	"fmt"
	"time"
)

// MetricRow represents a single metric data point
type MetricRow struct {
	ID         int64
	AppID      int64
	MetricType string
	Value      float64
	Unit       string
	PodName    string
	Timestamp  time.Time
}

// MetricStats represents aggregated statistics for a metric type
type MetricStats struct {
	MetricType string
	AvgValue   float64
	MaxValue   float64
	MinValue   float64
	Count      int64
}

// AppMetricsSummary represents aggregated metrics for an app
type AppMetricsSummary struct {
	AppName    string
	AvgCPU     float64
	MaxCPU     float64
	AvgMemory  float64
	MaxMemory  float64
	PodCount   int64 // ready pods at the last collection
	DataPoints int64
}

// GetMetricsForApp retrieves metrics for a specific app within a time period
func (db *DB) GetMetricsForApp(appName string, since time.Duration) ([]MetricRow, error) {
	query := `
		SELECT m.id, m.app_id, m.metric_type, m.value, m.unit, m.pod_name, m.timestamp
		FROM metrics m
		JOIN apps a ON m.app_id = a.id
		WHERE a.name = ? AND m.timestamp > datetime('now', ?)
		ORDER BY m.timestamp DESC`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))
	rows, err := db.conn.Query(query, appName, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("failed to query metrics: %w", err)
	}
	defer rows.Close()

	var metrics []MetricRow
	for rows.Next() {
		var m MetricRow
		var podName sql.NullString
		var unit sql.NullString

		err := rows.Scan(&m.ID, &m.AppID, &m.MetricType, &m.Value, &unit, &podName, &m.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("failed to scan metric row: %w", err)
		}

		if unit.Valid {
			m.Unit = unit.String
		}
		if podName.Valid {
			m.PodName = podName.String
		}

		metrics = append(metrics, m)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating metric rows: %w", err)
	}

	return metrics, nil
}

// GetMetricsSummaryForApp retrieves aggregated metrics for a specific app
func (db *DB) GetMetricsSummaryForApp(appName string, since time.Duration) (*AppMetricsSummary, error) {
	query := `
		SELECT
			a.name,
			COALESCE(AVG(CASE WHEN m.metric_type = 'cpu' THEN m.value END), 0) as avg_cpu,
			COALESCE(MAX(CASE WHEN m.metric_type = 'cpu' THEN m.value END), 0) as max_cpu,
			COALESCE(AVG(CASE WHEN m.metric_type = 'memory' THEN m.value END), 0) as avg_memory,
			COALESCE(MAX(CASE WHEN m.metric_type = 'memory' THEN m.value END), 0) as max_memory,
			COALESCE((
				SELECT CAST(r.value AS INTEGER) FROM metrics r
				WHERE r.app_id = a.id AND r.metric_type = 'replicas_ready' AND r.timestamp > datetime('now', ?)
				ORDER BY r.id DESC LIMIT 1), 0) as pod_count,
			COUNT(*) as data_points
		FROM apps a
		LEFT JOIN metrics m ON a.id = m.app_id
			AND m.timestamp > datetime('now', ?)
		WHERE a.name = ?
		GROUP BY a.id, a.name`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))

	var summary AppMetricsSummary
	err := db.conn.QueryRow(query, sinceStr, sinceStr, appName).Scan(
		&summary.AppName,
		&summary.AvgCPU,
		&summary.MaxCPU,
		&summary.AvgMemory,
		&summary.MaxMemory,
		&summary.PodCount,
		&summary.DataPoints,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("app %s not found", appName)
		}
		return nil, fmt.Errorf("failed to get metrics summary: %w", err)
	}

	return &summary, nil
}

// GetMetricsSummaryForAllApps retrieves aggregated metrics for all apps
func (db *DB) GetMetricsSummaryForAllApps(since time.Duration) ([]AppMetricsSummary, error) {
	query := `
		SELECT
			a.name,
			COALESCE(AVG(CASE WHEN m.metric_type = 'cpu' THEN m.value END), 0) as avg_cpu,
			COALESCE(MAX(CASE WHEN m.metric_type = 'cpu' THEN m.value END), 0) as max_cpu,
			COALESCE(AVG(CASE WHEN m.metric_type = 'memory' THEN m.value END), 0) as avg_memory,
			COALESCE(MAX(CASE WHEN m.metric_type = 'memory' THEN m.value END), 0) as max_memory,
			COALESCE((
				SELECT CAST(r.value AS INTEGER) FROM metrics r
				WHERE r.app_id = a.id AND r.metric_type = 'replicas_ready' AND r.timestamp > datetime('now', ?)
				ORDER BY r.id DESC LIMIT 1), 0) as pod_count,
			COUNT(*) as data_points
		FROM apps a
		LEFT JOIN metrics m ON a.id = m.app_id
			AND m.timestamp > datetime('now', ?)
		GROUP BY a.id, a.name
		ORDER BY a.name`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))
	rows, err := db.conn.Query(query, sinceStr, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("failed to query metrics summaries: %w", err)
	}
	defer rows.Close()

	var summaries []AppMetricsSummary
	for rows.Next() {
		var summary AppMetricsSummary
		err := rows.Scan(
			&summary.AppName,
			&summary.AvgCPU,
			&summary.MaxCPU,
			&summary.AvgMemory,
			&summary.MaxMemory,
			&summary.PodCount,
			&summary.DataPoints,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan metrics summary row: %w", err)
		}

		summaries = append(summaries, summary)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating metrics summary rows: %w", err)
	}

	return summaries, nil
}

// GetLatestMetricValue gets the most recent value for a specific metric type
func (db *DB) GetLatestMetricValue(appName, metricType string) (float64, error) {
	query := `
		SELECT m.value
		FROM metrics m
		JOIN apps a ON m.app_id = a.id
		WHERE a.name = ? AND m.metric_type = ?
		ORDER BY m.timestamp DESC
		LIMIT 1`

	var value float64
	err := db.conn.QueryRow(query, appName, metricType).Scan(&value)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("no metrics found for app %s, type %s", appName, metricType)
		}
		return 0, fmt.Errorf("failed to get latest metric: %w", err)
	}

	return value, nil
}

// SaveMetric stores a single metric data point
func (db *DB) SaveMetric(appName, metricType string, value float64, unit, podName string) error {
	appID, err := db.GetOrCreateApp(appName)
	if err != nil {
		return fmt.Errorf("failed to get/create app: %w", err)
	}

	query := `
		INSERT INTO metrics (app_id, metric_type, value, unit, pod_name)
		VALUES (?, ?, ?, ?, ?)`

	_, err = db.conn.Exec(query, appID, metricType, value, unit, podName)
	if err != nil {
		return fmt.Errorf("failed to save metric: %w", err)
	}

	return nil
}

// SaveMetrics stores multiple metric data points in a transaction
func (db *DB) SaveMetrics(metrics []MetricRow) error {
	if len(metrics) == 0 {
		return nil
	}

	tx, err := db.BeginTx()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO metrics (app_id, metric_type, value, unit, pod_name)
		VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer stmt.Close()

	for _, m := range metrics {
		_, err := stmt.Exec(m.AppID, m.MetricType, m.Value, m.Unit, m.PodName)
		if err != nil {
			return fmt.Errorf("failed to insert metric: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// GetMetricStats returns statistical aggregates for a specific metric type
func (db *DB) GetMetricStats(appName, metricType string, since time.Duration) (*MetricStats, error) {
	query := `
		SELECT
			m.metric_type,
			AVG(m.value) as avg_value,
			MAX(m.value) as max_value,
			MIN(m.value) as min_value,
			COUNT(*) as count
		FROM metrics m
		JOIN apps a ON m.app_id = a.id
		WHERE a.name = ? AND m.metric_type = ? AND m.timestamp > datetime('now', ?)
		GROUP BY m.metric_type`

	sinceStr := fmt.Sprintf("-%d seconds", int(since.Seconds()))

	var stats MetricStats
	err := db.conn.QueryRow(query, appName, metricType, sinceStr).Scan(
		&stats.MetricType,
		&stats.AvgValue,
		&stats.MaxValue,
		&stats.MinValue,
		&stats.Count,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("no metrics found for app %s, type %s", appName, metricType)
		}
		return nil, fmt.Errorf("failed to get metric stats: %w", err)
	}

	return &stats, nil
}

// CleanupOldMetrics removes metrics older than the specified duration
func (db *DB) CleanupOldMetrics(olderThan time.Duration) (int64, error) {
	query := `DELETE FROM metrics WHERE timestamp < datetime('now', ?)`

	sinceStr := fmt.Sprintf("-%d seconds", int(olderThan.Seconds()))
	result, err := db.conn.Exec(query, sinceStr)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup old metrics: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}

	return rowsAffected, nil
}
