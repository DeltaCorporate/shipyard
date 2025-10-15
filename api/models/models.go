package models

import "time"

// AppSummary represents a summary of an application
type AppSummary struct {
	Name         string    `json:"name"`
	Namespace    string    `json:"namespace"`
	Image        string    `json:"image"`
	Replicas     int       `json:"replicas"`
	Status       string    `json:"status"`
	HealthStatus string    `json:"health_status"`
	CPUUsage     float64   `json:"cpu_usage"`
	MemoryUsage  float64   `json:"memory_usage"`
	LastDeployed time.Time `json:"last_deployed"`
}

// AppDetails represents detailed information about an application
type AppDetails struct {
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	Image        string            `json:"image"`
	Replicas     int               `json:"replicas"`
	Status       string            `json:"status"`
	HealthStatus string            `json:"health_status"`
	Domains      []string          `json:"domains"`
	Env          map[string]string `json:"env"`
	Resources    ResourcesInfo     `json:"resources"`
	LastDeployed time.Time         `json:"last_deployed"`
}

// ResourcesInfo represents resource usage and limits
type ResourcesInfo struct {
	CPU    ResourceMetric `json:"cpu"`
	Memory ResourceMetric `json:"memory"`
}

// ResourceMetric represents a resource metric with current and limit values
type ResourceMetric struct {
	Current string `json:"current"`
	Limit   string `json:"limit"`
	Usage   string `json:"usage"` // percentage
}

// MetricsResponse represents metrics data for an app
type MetricsResponse struct {
	AppName  string         `json:"app_name"`
	Period   string         `json:"period"`
	CPU      []MetricPoint  `json:"cpu"`
	Memory   []MetricPoint  `json:"memory"`
	Pods     []MetricPoint  `json:"pods"`
	Summary  MetricsSummary `json:"summary"`
}

// MetricPoint represents a single metric data point
type MetricPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
	PodName   string    `json:"pod_name,omitempty"`
}

// MetricsSummary represents aggregated metrics
type MetricsSummary struct {
	CPUAvg    float64 `json:"cpu_avg"`
	CPUMax    float64 `json:"cpu_max"`
	MemoryAvg float64 `json:"memory_avg"`
	MemoryMax float64 `json:"memory_max"`
	PodsCount int     `json:"pods_count"`
}

// HealthResponse represents health check information
type HealthResponse struct {
	AppName       string              `json:"app_name"`
	Status        string              `json:"status"`
	StatusCode    int                 `json:"status_code"`
	ResponseTime  int                 `json:"response_time"`
	LastCheck     time.Time           `json:"last_check"`
	UptimePercent float64             `json:"uptime_percent"`
	History       []HealthCheckPoint  `json:"history"`
}

// HealthCheckPoint represents a single health check result
type HealthCheckPoint struct {
	Timestamp    time.Time `json:"timestamp"`
	Status       string    `json:"status"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time"`
}

// MonitoringSummary represents overall monitoring dashboard data
type MonitoringSummary struct {
	TotalApps         int             `json:"total_apps"`
	RunningPods       int             `json:"running_pods"`
	ActiveAlerts      int             `json:"active_alerts"`
	DeploymentsToday  int             `json:"deployments_today"`
	ClusterCPUUsage   float64         `json:"cluster_cpu_usage"`
	ClusterMemoryUsage float64        `json:"cluster_memory_usage"`
	Apps              []AppSummary    `json:"apps"`
	RecentAlerts      []Alert         `json:"recent_alerts"`
}

// Alert represents an alert
type Alert struct {
	ID            int64     `json:"id"`
	AppName       string    `json:"app_name"`
	AlertType     string    `json:"alert_type"`
	Severity      string    `json:"severity"`
	Message       string    `json:"message"`
	Threshold     float64   `json:"threshold"`
	CurrentValue  float64   `json:"current_value"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	ResolvedAt    *time.Time `json:"resolved_at,omitempty"`
}

// ErrorResponse represents an API error response
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}
