package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/shipyard/api/models"
	"github.com/shipyard/cli/pkg/database"
)

// MonitoringHandler handles monitoring-related requests
type MonitoringHandler struct {
	db *database.DB
}

// NewMonitoringHandler creates a new monitoring handler
func NewMonitoringHandler(db *database.DB) *MonitoringHandler {
	return &MonitoringHandler{db: db}
}

// GetSummary returns overall monitoring dashboard data
func (h *MonitoringHandler) GetSummary(w http.ResponseWriter, r *http.Request) {
	// Get all apps
	conn := h.db.GetConnection()
	rows, err := conn.Query(`
		SELECT DISTINCT a.name
		FROM apps a
		ORDER BY a.name
	`)
	if err != nil {
		respondError(w, "Failed to fetch monitoring data", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var apps []models.AppSummary
	totalPods := 0

	for rows.Next() {
		var appName string
		if err := rows.Scan(&appName); err != nil {
			continue
		}

		// Get metrics
		metrics, err := h.db.GetMetricsSummaryForApp(appName, 5*time.Minute)
		if err != nil {
			continue
		}

		// Get health
		healthSummary, _ := h.db.GetHealthSummary(appName, 24*time.Hour)
		healthStatus := "unknown"
		if healthSummary != nil {
			healthStatus = healthSummary.LastCheckStatus
		}

		apps = append(apps, models.AppSummary{
			Name:         appName,
			Status:       "running",
			HealthStatus: healthStatus,
			CPUUsage:     metrics.AvgCPU,
			MemoryUsage:  metrics.AvgMemory,
			Replicas:     int(metrics.PodCount),
		})

		totalPods += int(metrics.PodCount)
	}

	// Get active alerts with app names
	alertRows, _ := conn.Query(`
		SELECT al.id, a.name, al.alert_type, al.threshold, al.current_value,
		       al.severity, al.status, al.message, al.created_at
		FROM alerts al
		JOIN apps a ON al.app_id = a.id
		WHERE al.status = 'active'
		ORDER BY al.created_at DESC
		LIMIT 10
	`)
	var recentAlerts []models.Alert
	if alertRows != nil {
		defer alertRows.Close()
		for alertRows.Next() {
			var alert models.Alert
			if err := alertRows.Scan(
				&alert.ID,
				&alert.AppName,
				&alert.AlertType,
				&alert.Threshold,
				&alert.CurrentValue,
				&alert.Severity,
				&alert.Status,
				&alert.Message,
				&alert.CreatedAt,
			); err == nil {
				recentAlerts = append(recentAlerts, alert)
			}
		}
	}

	// Get deployments today
	deploymentsToday := 0
	deployRows, err := conn.Query(`
		SELECT COUNT(*)
		FROM deployments
		WHERE DATE(created_at) = DATE('now')
	`)
	if err == nil && deployRows.Next() {
		deployRows.Scan(&deploymentsToday)
		deployRows.Close()
	}

	// Calculate cluster-wide resource usage
	var totalCPU, totalMemory float64
	var cpuCount, memoryCount int
	for _, app := range apps {
		if app.CPUUsage > 0 {
			totalCPU += app.CPUUsage
			cpuCount++
		}
		if app.MemoryUsage > 0 {
			totalMemory += app.MemoryUsage
			memoryCount++
		}
	}

	clusterCPUUsage := 0.0
	clusterMemoryUsage := 0.0
	if cpuCount > 0 {
		clusterCPUUsage = totalCPU / float64(cpuCount)
	}
	if memoryCount > 0 {
		clusterMemoryUsage = totalMemory / float64(memoryCount)
	}

	response := models.MonitoringSummary{
		TotalApps:          len(apps),
		RunningPods:        totalPods,
		ActiveAlerts:       len(recentAlerts),
		DeploymentsToday:   deploymentsToday,
		ClusterCPUUsage:    clusterCPUUsage,
		ClusterMemoryUsage: clusterMemoryUsage,
		Apps:               apps,
		RecentAlerts:       recentAlerts,
	}

	respondJSON(w, response, http.StatusOK)
}

// StreamMetrics streams real-time metrics using Server-Sent Events
func (h *MonitoringHandler) StreamMetrics(w http.ResponseWriter, r *http.Request) {
	// Try to get the underlying flusher
	// Some middleware wraps the ResponseWriter, we need to unwrap it
	flusher, ok := w.(http.Flusher)
	if !ok {
		// Try to unwrap if it's wrapped by middleware
		if unwrapped, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			if f, ok := unwrapped.Unwrap().(http.Flusher); ok {
				flusher = f
				ok = true
			}
		}
	}

	if !ok {
		// Log the actual type for debugging
		fmt.Printf("SSE Error: ResponseWriter type is %T, does not support Flusher\n", w)
		respondError(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	// Set headers for SSE
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// Create a ticker for periodic updates
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	// Listen for client disconnect
	ctx := r.Context()

	for {
		select {
		case <-ctx.Done():
			// Client disconnected
			return
		case <-ticker.C:
			// Get latest metrics summary
			conn := h.db.GetConnection()
			rows, err := conn.Query(`
				SELECT DISTINCT a.name
				FROM apps a
				ORDER BY a.name
			`)
			if err != nil {
				continue
			}

			var apps []models.AppSummary
			for rows.Next() {
				var appName string
				if err := rows.Scan(&appName); err != nil {
					continue
				}

				metrics, err := h.db.GetMetricsSummaryForApp(appName, 1*time.Minute)
				if err != nil {
					continue
				}

				healthSummary, _ := h.db.GetHealthSummary(appName, 1*time.Hour)
				healthStatus := "unknown"
				if healthSummary != nil {
					healthStatus = healthSummary.LastCheckStatus
				}

				apps = append(apps, models.AppSummary{
					Name:         appName,
					Status:       "running",
					HealthStatus: healthStatus,
					CPUUsage:     metrics.AvgCPU,
					MemoryUsage:  metrics.AvgMemory,
					Replicas:     int(metrics.PodCount),
				})
			}
			rows.Close()

			// Send SSE event
			data, _ := json.Marshal(apps)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
