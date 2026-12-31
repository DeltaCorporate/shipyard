package handlers

import (
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/shipyard/api/models"
	"github.com/shipyard/cli/pkg/database"
)

// AppsHandler handles application-related requests
type AppsHandler struct {
	db *database.DB
}

// NewAppsHandler creates a new apps handler
func NewAppsHandler(db *database.DB) *AppsHandler {
	return &AppsHandler{db: db}
}

// ListApps returns a list of all applications
func (h *AppsHandler) ListApps(w http.ResponseWriter, r *http.Request) {
	// Get all apps from database
	conn := h.db.GetConnection()
	rows, err := conn.Query(`
		SELECT DISTINCT a.name
		FROM apps a
		ORDER BY a.name
	`)
	if err != nil {
		respondError(w, "Failed to fetch apps", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var apps []models.AppSummary
	for rows.Next() {
		var appName string
		if err := rows.Scan(&appName); err != nil {
			continue
		}

		// Get latest metrics for this app
		summary, err := h.db.GetMetricsSummaryForApp(appName, 5*time.Minute)
		if err != nil {
			// App exists but no metrics yet
			apps = append(apps, models.AppSummary{
				Name:   appName,
				Status: "unknown",
			})
			continue
		}

		// Get health status
		healthSummary, _ := h.db.GetHealthSummary(appName, 24*time.Hour)
		healthStatus := "unknown"
		if healthSummary != nil {
			healthStatus = healthSummary.LastCheckStatus
		}

		apps = append(apps, models.AppSummary{
			Name:         appName,
			Status:       podStatus(summary.PodCount),
			HealthStatus: healthStatus,
			CPUUsage:     summary.AvgCPU,
			MemoryUsage:  summary.AvgMemory,
			Replicas:     int(summary.PodCount),
		})
	}

	respondJSON(w, apps, http.StatusOK)
}

// GetApp returns detailed information about a specific app
func (h *AppsHandler) GetApp(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	appName := vars["name"]

	// Get app metrics
	metrics, err := h.db.GetMetricsSummaryForApp(appName, 1*time.Hour)
	if err != nil {
		respondError(w, "App not found", http.StatusNotFound)
		return
	}

	// Get health status
	healthSummary, _ := h.db.GetHealthSummary(appName, 24*time.Hour)
	healthStatus := "unknown"
	if healthSummary != nil {
		healthStatus = healthSummary.LastCheckStatus
	}

	app := models.AppDetails{
		Name:         appName,
		Status:       podStatus(metrics.PodCount),
		HealthStatus: healthStatus,
		Replicas:     int(metrics.PodCount),
		Resources: models.ResourcesInfo{
			CPU: models.ResourceMetric{
				Current: formatCPU(metrics.AvgCPU),
				Usage:   formatPercentage(metrics.AvgCPU),
			},
			Memory: models.ResourceMetric{
				Current: formatMemory(metrics.AvgMemory),
				Usage:   formatPercentage(metrics.AvgMemory / 512 * 100), // Assuming 512MB limit
			},
		},
	}

	respondJSON(w, app, http.StatusOK)
}

// GetAppMetrics returns metrics for a specific app
func (h *AppsHandler) GetAppMetrics(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	appName := vars["name"]

	// Parse query parameters
	period := r.URL.Query().Get("period")
	duration := 1 * time.Hour
	if period == "24h" {
		duration = 24 * time.Hour
	} else if period == "7d" {
		duration = 7 * 24 * time.Hour
	}

	// Get metrics from database
	dbMetrics, err := h.db.GetMetricsForApp(appName, duration)
	if err != nil {
		respondError(w, "Failed to fetch metrics", http.StatusInternalServerError)
		return
	}

	// Convert to API format
	var cpuPoints, memoryPoints, podPoints []models.MetricPoint
	for _, m := range dbMetrics {
		point := models.MetricPoint{
			Timestamp: m.Timestamp,
			Value:     m.Value,
			PodName:   m.PodName,
		}

		switch m.MetricType {
		case "cpu":
			cpuPoints = append(cpuPoints, point)
		case "memory":
			memoryPoints = append(memoryPoints, point)
		case "pods":
			podPoints = append(podPoints, point)
		}
	}

	// Get summary
	summary, _ := h.db.GetMetricsSummaryForApp(appName, duration)

	response := models.MetricsResponse{
		AppName: appName,
		Period:  period,
		CPU:     cpuPoints,
		Memory:  memoryPoints,
		Pods:    podPoints,
		Summary: models.MetricsSummary{
			CPUAvg:    summary.AvgCPU,
			CPUMax:    summary.MaxCPU,
			MemoryAvg: summary.AvgMemory,
			MemoryMax: summary.MaxMemory,
			PodsCount: int(summary.PodCount),
		},
	}

	respondJSON(w, response, http.StatusOK)
}

// GetAppHealth returns health check information for a specific app
func (h *AppsHandler) GetAppHealth(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	appName := vars["name"]

	// Get health summary
	summary, err := h.db.GetHealthSummary(appName, 24*time.Hour)
	if err != nil {
		respondError(w, "Failed to fetch health data", http.StatusInternalServerError)
		return
	}

	// Get history
	history, _ := h.db.GetHealthCheckHistory(appName, 24*time.Hour)
	var historyPoints []models.HealthCheckPoint
	lastCode := 0
	for _, hc := range history {
		statusCode := 0
		responseTime := 0
		if hc.StatusCode != nil {
			statusCode = *hc.StatusCode
		}
		if hc.ResponseTime != nil {
			responseTime = *hc.ResponseTime
		}

		if len(historyPoints) == 0 { // the last check comes first
			lastCode = statusCode
		}
		historyPoints = append(historyPoints, models.HealthCheckPoint{
			Timestamp:    hc.CheckedAt,
			Status:       hc.Status,
			StatusCode:   statusCode,
			ResponseTime: responseTime,
		})
	}

	response := models.HealthResponse{
		AppName:       appName,
		Status:        summary.LastCheckStatus,
		StatusCode:    lastCode,
		LastCheck:     summary.LastCheckTime,
		ResponseTime:  int(summary.AvgResponseTime),
		UptimePercent: summary.HealthPercentage,
		History:       historyPoints,
	}

	respondJSON(w, response, http.StatusOK)
}

// Helper functions (use functions from utils.go)
func formatCPU(value float64) string {
	return formatCPUValue(value)
}

func formatMemory(value float64) string {
	return formatMemoryValue(value)
}

func formatPercentage(value float64) string {
	return formatPercentageValue(value)
}
