package models

import "time"

// AppSummary represents the state of an application at the last collection.
// Values are null when nothing was collected recently.
type AppSummary struct {
	Name            string     `json:"name"`
	Namespace       string     `json:"namespace"`
	Image           string     `json:"image"`
	Version         string     `json:"version"`
	Status          string     `json:"status"` // running, degraded, down, stopped or unknown
	HealthStatus    string     `json:"health_status"`
	Replicas        *float64   `json:"replicas"` // ready pods
	DesiredReplicas *float64   `json:"desired_replicas"`
	CPUMillicores   *float64   `json:"cpu_millicores"` // all pods together
	MemoryBytes     *float64   `json:"memory_bytes"`   // all pods together
	CollectedAt     *time.Time `json:"collected_at"`
	LastDeployed    *time.Time `json:"last_deployed"`
}

// AppDetails represents detailed information about an application
type AppDetails struct {
	AppSummary
	Port        int           `json:"port"`
	ServiceType string        `json:"service_type"`
	CICD        bool          `json:"cicd"`
	Resources   ResourcesInfo `json:"resources"`
	Scaling     ScalingInfo   `json:"scaling"`
	Probes      ProbesInfo    `json:"probes"`
	Domains     []string      `json:"domains"`
	EnvNames    []string      `json:"env_names"` // values can be sensitive
	Deployments []Deployment  `json:"deployments"`
}

// ResourcesInfo holds the limits of one pod, as written in paas.yaml
type ResourcesInfo struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// ScalingInfo holds the autoscaling settings
type ScalingInfo struct {
	Min       int `json:"min"`
	Max       int `json:"max"`
	TargetCPU int `json:"target_cpu"`
}

// ProbesInfo holds the paths that Kubernetes calls
type ProbesInfo struct {
	Liveness  string `json:"liveness"`
	Readiness string `json:"readiness"`
}

// Deployment represents one deployment made with the CLI
type Deployment struct {
	AppName    string    `json:"app_name"`
	Version    string    `json:"version"`
	Image      string    `json:"image"`
	Status     string    `json:"status"` // pending, success or failed
	RollbackTo string    `json:"rollback_to"`
	Error      string    `json:"error"`
	DeployedAt time.Time `json:"deployed_at"`
}

// MetricsResponse represents metrics data for an app
type MetricsResponse struct {
	AppName string         `json:"app_name"`
	Period  string         `json:"period"`
	Points  []MetricPoint  `json:"points"`
	Summary MetricsSummary `json:"summary"`
}

// MetricPoint is an average over a slice of the period, all pods together.
// Values are null when nothing was collected then.
type MetricPoint struct {
	Timestamp     time.Time `json:"timestamp"`
	CPUMillicores *float64  `json:"cpu_millicores"`
	MemoryBytes   *float64  `json:"memory_bytes"`
	Pods          *float64  `json:"pods"`
}

// MetricsSummary represents the highest values of the period, all pods together
type MetricsSummary struct {
	CPUMax    *float64 `json:"cpu_max_millicores"`
	MemoryMax *float64 `json:"memory_max_bytes"`
}

// HealthResponse represents health check information
type HealthResponse struct {
	AppName       string             `json:"app_name"`
	Status        string             `json:"status"`
	StatusCode    int                `json:"status_code"`
	ResponseTime  int                `json:"response_time"`
	LastCheck     *time.Time         `json:"last_check"`
	UptimePercent *float64           `json:"uptime_percent"` // over 24 hours, null without any check
	History       []HealthCheckPoint `json:"history"`
}

// HealthCheckPoint represents a single health check result
type HealthCheckPoint struct {
	Timestamp    time.Time `json:"timestamp"`
	Status       string    `json:"status"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time"`
	Error        string    `json:"error"`
}

// MonitoringSummary represents overall monitoring dashboard data
type MonitoringSummary struct {
	TotalApps          int          `json:"total_apps"`
	RunningPods        int          `json:"running_pods"`
	ActiveAlerts       int          `json:"active_alerts"`
	DeploymentsLastDay int          `json:"deployments_last_day"`
	CPUMillicores      *float64     `json:"cpu_millicores"` // all apps together
	MemoryBytes        *float64     `json:"memory_bytes"`   // all apps together
	RecentDeployments  []Deployment `json:"recent_deployments"`
	Apps               []AppSummary `json:"apps"`
	RecentAlerts       []Alert      `json:"recent_alerts"`
}

// Alert represents an alert
type Alert struct {
	ID             int64      `json:"id"`
	AppName        string     `json:"app_name"`
	AlertType      string     `json:"alert_type"`
	Severity       string     `json:"severity"`
	Message        string     `json:"message"`
	Threshold      float64    `json:"threshold"`
	CurrentValue   float64    `json:"current_value"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
}

// ErrorResponse represents an API error response
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}
