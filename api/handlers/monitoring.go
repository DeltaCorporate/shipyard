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
	apps, err := listApps(h.db)
	if err != nil {
		respondError(w, "Failed to fetch monitoring data", http.StatusInternalServerError)
		return
	}

	recentAlerts, err := activeAlerts(h.db)
	if err != nil {
		respondError(w, "Failed to fetch alerts", http.StatusInternalServerError)
		return
	}
	alertCount := len(recentAlerts)
	if alertCount > 10 {
		recentAlerts = recentAlerts[:10]
	}

	deploymentsToday := 0
	err = h.db.GetConnection().QueryRow("SELECT COUNT(*) FROM deployments WHERE substr(deployed_at, 1, 10) = date('now')").Scan(&deploymentsToday)
	if err != nil {
		respondError(w, "Failed to count deployments", http.StatusInternalServerError)
		return
	}

	deployments, err := listDeployments(h.db, "", 6)
	if err != nil {
		respondError(w, "Failed to fetch deployments", http.StatusInternalServerError)
		return
	}

	response := models.MonitoringSummary{
		TotalApps:         len(apps),
		ActiveAlerts:      alertCount,
		DeploymentsToday:  deploymentsToday,
		RecentDeployments: deployments,
		Apps:              apps,
		RecentAlerts:      recentAlerts,
	}
	for _, app := range apps {
		if app.Replicas != nil {
			response.RunningPods += int(*app.Replicas)
		}
		response.CPUMillicores = add(response.CPUMillicores, app.CPUMillicores)
		response.MemoryBytes = add(response.MemoryBytes, app.MemoryBytes)
	}

	respondJSON(w, response, http.StatusOK)
}

// add ignores missing values, and stays nil when all are missing.
func add(total, value *float64) *float64 {
	if total == nil || value == nil {
		if total == nil {
			return value
		}
		return total
	}
	sum := *total + *value
	return &sum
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
			apps, err := listApps(h.db)
			if err != nil {
				continue
			}

			// Send SSE event
			data, _ := json.Marshal(apps)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
