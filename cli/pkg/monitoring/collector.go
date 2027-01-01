package monitoring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// MemoryThresholdMB is the memory of a pod above which an alert is raised.
const MemoryThresholdMB = 500

const defaultCPUThreshold = 80.0

// defaultHealthPath in the configuration means that nobody chose another one there.
const defaultHealthPath = "/health"

// CPUThreshold returns the CPU of a pod above which an alert is raised, in percent of one core.
func CPUThreshold(db *database.DB, appName string) (float64, error) {
	var threshold float64
	err := db.GetConnection().QueryRow(`
		SELECT COALESCE(c.cpu_threshold, ?) FROM apps a
		LEFT JOIN monitoring_config c ON c.app_id = a.id WHERE a.name = ?`, defaultCPUThreshold, appName).Scan(&threshold)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("no app named %s was deployed from this machine", appName)
	}
	return threshold, err
}

// Collector handles metrics collection from Kubernetes
type Collector struct {
	db     *database.DB
	k8s    *k8s.Client
	ctx    context.Context
	cancel context.CancelFunc
}

// NewCollector creates a new metrics collector
func NewCollector() (*Collector, error) {
	db, err := database.NewDB()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	k8sClient, err := k8s.NewClient()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize k8s client: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &Collector{
		db:     db,
		k8s:    k8sClient,
		ctx:    ctx,
		cancel: cancel,
	}, nil
}

// Close stops the collector and closes connections
func (c *Collector) Close() error {
	c.cancel()
	return c.db.Close()
}

// CollectMetrics collects metrics for all or specific applications
func (c *Collector) CollectMetrics(appName string) error {
	// Get applications to monitor
	apps, err := c.getAppsToMonitor(appName)
	if err != nil {
		return fmt.Errorf("failed to get apps: %w", err)
	}

	for _, app := range apps {
		if err := c.collectAppMetrics(app); err != nil {
			fmt.Printf("Warning: failed to collect metrics for %s: %v\n", app.Name, err)
		}
	}

	return nil
}

// collectAppMetrics collects all metrics for a specific application
func (c *Collector) collectAppMetrics(app App) error {
	// Collect pod metrics
	if err := c.collectPodMetrics(app); err != nil {
		return fmt.Errorf("failed to collect pod metrics: %w", err)
	}

	// Collect deployment metrics
	if err := c.collectDeploymentMetrics(app); err != nil {
		return fmt.Errorf("failed to collect deployment metrics: %w", err)
	}

	// Perform health checks
	if err := c.performHealthCheck(app); err != nil {
		fmt.Printf("Warning: health check failed for %s: %v\n", app.Name, err)
	}

	// Check alert conditions
	if err := c.checkAlerts(app); err != nil {
		fmt.Printf("Warning: alert check failed for %s: %v\n", app.Name, err)
	}

	return nil
}

// collectPodMetrics collects CPU and memory metrics from pods
func (c *Collector) collectPodMetrics(app App) error {
	// Get pods for the application
	client, name, err := c.LocateApp(app.Name)
	if err != nil {
		return err
	}
	pods, err := client.GetPods(name)
	if err != nil {
		return fmt.Errorf("failed to get pods: %w", err)
	}

	// Get pod metrics from metrics-server
	podMetrics, err := client.GetPodMetrics(name, pods)
	if err != nil {
		return fmt.Errorf("failed to get pod metrics: %w", err)
	}

	now := time.Now()

	metrics := []Metric{{AppID: app.ID, Type: MetricTypePods, Value: float64(len(pods)), Unit: "count", Timestamp: now}}
	for _, pod := range podMetrics {
		millicores, bytes := k8s.PodUsage(pod)
		metrics = append(metrics,
			Metric{AppID: app.ID, Type: MetricTypeCPU, Value: float64(millicores), Unit: "millicores", PodName: pod.Name, Timestamp: now},
			Metric{AppID: app.ID, Type: MetricTypeMemory, Value: float64(bytes), Unit: "bytes", PodName: pod.Name, Timestamp: now})
	}
	return storeMetrics(c.db, metrics)
}

// collectDeploymentMetrics collects deployment-level metrics
func (c *Collector) collectDeploymentMetrics(app App) error {
	client, name, err := c.LocateApp(app.Name)
	if err != nil {
		return err
	}
	deployment, err := client.GetDeployment(name)
	if err != nil {
		return fmt.Errorf("failed to get deployment: %w", err)
	}

	now := time.Now()

	return storeMetrics(c.db, []Metric{
		{AppID: app.ID, Type: "replicas_desired", Value: float64(*deployment.Spec.Replicas), Unit: "count", Timestamp: now},
		{AppID: app.ID, Type: "replicas_ready", Value: float64(deployment.Status.ReadyReplicas), Unit: "count", Timestamp: now},
	})
}

// performHealthCheck performs HTTP health checks on application endpoints
func (c *Collector) performHealthCheck(app App) error {
	config, err := c.getMonitoringConfig(app.ID)
	if err != nil {
		return fmt.Errorf("failed to get monitoring config: %w", err)
	}

	if !config.Enabled {
		return nil
	}

	client, name, err := c.LocateApp(app.Name)
	if err != nil {
		return err
	}
	service, err := client.GetService(name)
	if err != nil {
		return fmt.Errorf("failed to get service: %w", err)
	}
	if len(service.Spec.Ports) == 0 {
		return fmt.Errorf("service %s has no port", name)
	}
	deployment, err := client.GetDeployment(name)
	if err != nil {
		return fmt.Errorf("failed to get deployment: %w", err)
	}

	path := config.HealthCheckPath
	if path == defaultHealthPath {
		path = probePath(deployment, service.Spec.Ports[0].TargetPort)
	}
	check := HealthCheck{AppID: app.ID, Endpoint: path, Method: "GET", CheckedAt: time.Now()}
	if path == "" {
		check.Endpoint = "/"
	}

	answer, err := client.RequestService(name, service.Spec.Ports[0].Port, check.Endpoint,
		time.Duration(config.HealthCheckTimeout)*time.Second)
	if k8serrors.IsForbidden(err) {
		return fmt.Errorf("you need the right to get services/proxy: %w", err) // says nothing about the app
	}
	check.ResponseTime = int(time.Since(check.CheckedAt).Milliseconds())
	check.StatusCode = answer
	var timeout interface{ Timeout() bool }
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		check.Status, check.ErrorMessage = HealthStatusTimeout, fmt.Sprintf("no answer after %ds", config.HealthCheckTimeout)
	case err != nil:
		check.Status, check.ErrorMessage = HealthStatusError, err.Error()
	case isHealthy(answer, path != ""):
		check.Status = HealthStatusHealthy
	default:
		check.Status = HealthStatusUnhealthy
	}
	return c.storeHealthCheck(check)
}

// isHealthy follows the rule of Kubernetes for a path chosen by the user. Without any, "/" may
// well not exist: the app only has to answer without a server error.
func isHealthy(statusCode int, chosen bool) bool {
	if chosen {
		return statusCode >= 200 && statusCode < 400
	}
	return statusCode < 500
}

// probePath returns the health path of paas.yaml that Kubernetes requests on the port of the
// app, or "".
func probePath(deployment *appsv1.Deployment, port intstr.IntOrString) string {
	for _, container := range deployment.Spec.Template.Spec.Containers {
		for _, probe := range []*corev1.Probe{container.ReadinessProbe, container.LivenessProbe} {
			if probe != nil && probe.HTTPGet != nil && probe.HTTPGet.Path != "" && probe.HTTPGet.Port == port {
				return probe.HTTPGet.Path
			}
		}
	}
	return ""
}

// checkAlerts evaluates alert conditions and creates/resolves alerts
func (c *Collector) checkAlerts(app App) error {
	config, err := c.getMonitoringConfig(app.ID)
	if err != nil {
		return err
	}

	// Get recent metrics for alert evaluation
	metrics, err := c.getRecentMetrics(app.ID, time.Minute*5)
	if err != nil {
		return err
	}

	// Check CPU threshold
	if cpuMetric := c.getLatestMetric(metrics, MetricTypeCPU); cpuMetric != nil {
		cpuPercent := (cpuMetric.Value / 1000) * 100 // Convert millicores to percentage
		if cpuPercent > config.CPUThreshold {
			alert := Alert{
				AppID:        app.ID,
				Type:         "cpu_high",
				Threshold:    config.CPUThreshold,
				CurrentValue: cpuPercent,
				Severity:     AlertSeverityWarning,
				Status:       AlertStatusActive,
				Message:      fmt.Sprintf("CPU usage %.1f%% exceeds threshold %.1f%%", cpuPercent, config.CPUThreshold),
				CreatedAt:    time.Now(),
			}
			if cpuPercent > config.CPUThreshold*1.2 {
				alert.Severity = AlertSeverityCritical
			}
			c.createOrUpdateAlert(alert)
		} else {
			c.resolveAlert(app.ID, "cpu_high")
		}
	}

	// Check memory threshold
	if memMetric := c.getLatestMetric(metrics, MetricTypeMemory); memMetric != nil {
		memoryMB := memMetric.Value / (1024 * 1024)
		if memoryMB > MemoryThresholdMB {
			alert := Alert{
				AppID:        app.ID,
				Type:         "memory_high",
				Threshold:    MemoryThresholdMB,
				CurrentValue: memoryMB,
				Severity:     AlertSeverityWarning,
				Status:       AlertStatusActive,
				Message:      fmt.Sprintf("Memory usage %.0f MB exceeds threshold %d MB", memoryMB, MemoryThresholdMB),
				CreatedAt:    time.Now(),
			}
			c.createOrUpdateAlert(alert)
		} else {
			c.resolveAlert(app.ID, "memory_high")
		}
	}

	return nil
}

// Helper methods

// getLatestMetric returns the highest value of the last collection, which measures every pod.
func (c *Collector) getLatestMetric(metrics []Metric, metricType MetricType) *Metric {
	var highest *Metric
	for i, metric := range metrics { // last one first
		if metric.Type != metricType {
			continue
		}
		if highest != nil && !metric.Timestamp.Equal(highest.Timestamp) {
			break
		}
		if highest == nil || metric.Value > highest.Value {
			highest = &metrics[i]
		}
	}
	return highest
}

// Database operations

// storeMetrics writes the metrics together, so that nobody reads the total of only some of the pods.
func storeMetrics(db *database.DB, metrics []Metric) error {
	tx, err := db.GetConnection().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, metric := range metrics {
		if _, err := tx.Exec(`
			INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
			VALUES (?, ?, ?, ?, ?, ?)`,
			metric.AppID, string(metric.Type), metric.Value, metric.Unit, metric.PodName,
			metric.Timestamp.UTC(), // SQLite compares dates as text
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *Collector) storeHealthCheck(hc HealthCheck) error {
	query := `
		INSERT INTO health_checks (app_id, endpoint, method, status, status_code, response_time, error_message, checked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := c.db.GetConnection().Exec(query,
		hc.AppID,
		hc.Endpoint,
		hc.Method,
		string(hc.Status),
		hc.StatusCode,
		hc.ResponseTime,
		hc.ErrorMessage,
		hc.CheckedAt.UTC(),
	)
	return err
}

func (c *Collector) createOrUpdateAlert(alert Alert) error {
	// Check if alert already exists
	var existingID int64
	query := `SELECT id FROM alerts WHERE app_id = ? AND alert_type = ? AND status = 'active'`
	err := c.db.GetConnection().QueryRow(query, alert.AppID, alert.Type).Scan(&existingID)

	if err == nil {
		// Update existing alert
		updateQuery := `
			UPDATE alerts 
			SET current_value = ?, message = ?, severity = ?
			WHERE id = ?`
		_, err = c.db.GetConnection().Exec(updateQuery,
			alert.CurrentValue,
			alert.Message,
			string(alert.Severity),
			existingID,
		)
		return err
	}

	// Create new alert
	insertQuery := `
		INSERT INTO alerts (app_id, alert_type, threshold, current_value, severity, status, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	_, err = c.db.GetConnection().Exec(insertQuery,
		alert.AppID,
		alert.Type,
		alert.Threshold,
		alert.CurrentValue,
		string(alert.Severity),
		string(alert.Status),
		alert.Message,
		alert.CreatedAt.UTC(),
	)
	return err
}

func (c *Collector) resolveAlert(appID int64, alertType string) error {
	query := `
		UPDATE alerts 
		SET status = 'resolved', resolved_at = CURRENT_TIMESTAMP
		WHERE app_id = ? AND alert_type = ? AND status = 'active'`

	_, err := c.db.GetConnection().Exec(query, appID, alertType)
	return err
}

func (c *Collector) getRecentMetrics(appID int64, duration time.Duration) ([]Metric, error) {
	query := `
		SELECT app_id, metric_type, value, unit, pod_name, timestamp
		FROM metrics
		WHERE app_id = ? AND timestamp > datetime('now', '-' || ? || ' seconds')
		ORDER BY id DESC` // older versions stored local times

	rows, err := c.db.GetConnection().Query(query, appID, int(duration.Seconds()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var metrics []Metric
	for rows.Next() {
		var metric Metric
		var metricType string
		err := rows.Scan(
			&metric.AppID,
			&metricType,
			&metric.Value,
			&metric.Unit,
			&metric.PodName,
			&metric.Timestamp,
		)
		if err != nil {
			continue
		}
		metric.Type = MetricType(metricType)
		metrics = append(metrics, metric)
	}

	return metrics, nil
}

func (c *Collector) getMonitoringConfig(appID int64) (*MonitoringConfig, error) {
	query := `
		SELECT id, app_id, enabled, health_check_path, health_check_interval, health_check_timeout,
		       metrics_enabled, metrics_path, metrics_port, retention_days,
		       cpu_threshold, memory_threshold, error_rate_threshold, response_time_threshold,
		       created_at, updated_at
		FROM monitoring_config
		WHERE app_id = ?`

	var config MonitoringConfig
	err := c.db.GetConnection().QueryRow(query, appID).Scan(
		&config.ID,
		&config.AppID,
		&config.Enabled,
		&config.HealthCheckPath,
		&config.HealthCheckInterval,
		&config.HealthCheckTimeout,
		&config.MetricsEnabled,
		&config.MetricsPath,
		&config.MetricsPort,
		&config.RetentionDays,
		&config.CPUThreshold,
		&config.MemoryThreshold,
		&config.ErrorRateThreshold,
		&config.ResponseTimeThreshold,
		&config.CreatedAt,
		&config.UpdatedAt,
	)

	if err != nil {
		// Create default config if not exists
		defaultConfig := &MonitoringConfig{
			AppID:                 appID,
			Enabled:               true,
			HealthCheckPath:       defaultHealthPath,
			HealthCheckInterval:   30,
			HealthCheckTimeout:    5,
			MetricsEnabled:        true,
			MetricsPath:           "/metrics",
			MetricsPort:           9090,
			RetentionDays:         7,
			CPUThreshold:          defaultCPUThreshold,
			MemoryThreshold:       85.0,
			ErrorRateThreshold:    5.0,
			ResponseTimeThreshold: 1000,
		}

		if err := c.createMonitoringConfig(defaultConfig); err != nil {
			return nil, err
		}
		return defaultConfig, nil
	}

	return &config, nil
}

func (c *Collector) createMonitoringConfig(config *MonitoringConfig) error {
	query := `
		INSERT INTO monitoring_config 
		(app_id, enabled, health_check_path, health_check_interval, health_check_timeout,
		 metrics_enabled, metrics_path, metrics_port, retention_days,
		 cpu_threshold, memory_threshold, error_rate_threshold, response_time_threshold)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := c.db.GetConnection().Exec(query,
		config.AppID,
		config.Enabled,
		config.HealthCheckPath,
		config.HealthCheckInterval,
		config.HealthCheckTimeout,
		config.MetricsEnabled,
		config.MetricsPath,
		config.MetricsPort,
		config.RetentionDays,
		config.CPUThreshold,
		config.MemoryThreshold,
		config.ErrorRateThreshold,
		config.ResponseTimeThreshold,
	)
	return err
}

// App represents an application for monitoring
type App struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
}

// GetAppsToMonitor returns apps to monitor (exported method)
func (c *Collector) GetAppsToMonitor(appName string) ([]App, error) {
	return c.getAppsToMonitor(appName)
}

// GetK8sClient returns the Kubernetes client (exported method)
func (c *Collector) GetK8sClient() *k8s.Client {
	return c.k8s
}

// LocateApp returns a client working in the namespace of an app, and the name of its resources
func (c *Collector) LocateApp(appName string) (*k8s.Client, string, error) {
	return manifests.LocateApp(c.k8s, c.db, appName)
}

// GetDB returns the database instance (exported method)
func (c *Collector) GetDB() *database.DB {
	return c.db
}

// GetActiveAlertsCount returns the count of active alerts for an app
func (c *Collector) GetActiveAlertsCount(appID int64) (int, error) {
	query := `SELECT COUNT(*) FROM alerts WHERE app_id = ? AND status = 'active'`
	var count int
	err := c.db.GetConnection().QueryRow(query, appID).Scan(&count)
	return count, err
}

// GetTotalActiveAlerts returns the total count of active alerts across all apps
func (c *Collector) GetTotalActiveAlerts() (int, error) {
	query := `SELECT COUNT(*) FROM alerts WHERE status = 'active'`
	var count int
	err := c.db.GetConnection().QueryRow(query).Scan(&count)
	return count, err
}

func (c *Collector) getAppsToMonitor(appName string) ([]App, error) {
	var query string
	var args []interface{}

	if appName != "" {
		query = "SELECT id, name FROM apps WHERE name = ?"
		args = []interface{}{appName}
	} else {
		query = "SELECT id, name FROM apps"
	}

	rows, err := c.db.GetConnection().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []App
	for rows.Next() {
		var app App
		if err := rows.Scan(&app.ID, &app.Name); err != nil {
			continue
		}
		apps = append(apps, app)
	}

	return apps, nil
}
