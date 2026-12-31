package handlers

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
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
	apps, err := listApps(h.db)
	if err != nil {
		respondAppError(w, err)
		return
	}
	respondJSON(w, apps, http.StatusOK)
}

// GetApp returns detailed information about a specific app
func (h *AppsHandler) GetApp(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	summary, config, err := describeApp(h.db, name)
	if err != nil {
		respondAppError(w, err)
		return
	}
	domains, err := queryStrings(h.db, `SELECT d.hostname FROM domains d JOIN apps a ON a.id = d.app_id
		WHERE a.name = ? ORDER BY d.hostname`, name)
	if err != nil {
		respondAppError(w, err)
		return
	}
	deployments, err := listDeployments(h.db, name, 20)
	if err != nil {
		respondAppError(w, err)
		return
	}
	envNames := []string{}
	for key := range config.Env {
		envNames = append(envNames, key)
	}
	sort.Strings(envNames)

	respondJSON(w, models.AppDetails{
		AppSummary:  summary,
		Port:        config.App.Port,
		ServiceType: config.Service.Type,
		CICD:        config.CICD.Enabled,
		Resources:   models.ResourcesInfo{CPU: config.Resources.CPU, Memory: config.Resources.Memory},
		Scaling:     models.ScalingInfo{Min: config.Scaling.Min, Max: config.Scaling.Max, TargetCPU: config.Scaling.TargetCPU},
		Probes:      models.ProbesInfo{Liveness: config.Health.Liveness.Path, Readiness: config.Health.Readiness.Path},
		Domains:     domains,
		EnvNames:    envNames,
		Deployments: deployments,
	}, http.StatusOK)
}

// periods gives the duration of each period, and of the slices that the chart shows.
var periods = map[string][2]time.Duration{
	"1h":  {time.Hour, time.Minute},
	"24h": {24 * time.Hour, 15 * time.Minute},
	"7d":  {7 * 24 * time.Hour, time.Hour},
}

// GetAppMetrics returns metrics for a specific app
func (h *AppsHandler) GetAppMetrics(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	period := r.URL.Query().Get("period")
	if period == "" {
		period = "1h"
	}
	durations, ok := periods[period]
	if !ok {
		respondError(w, "The period must be 1h, 24h or 7d", http.StatusBadRequest)
		return
	}
	id, err := appID(h.db, name)
	if err != nil {
		respondAppError(w, err)
		return
	}

	slice := int64(durations[1].Seconds())
	last := time.Now().Unix() / slice
	first := last - int64(durations[0]/durations[1]) + 1
	points := make([]models.MetricPoint, last-first+1)
	for i := range points {
		points[i].Timestamp = time.Unix((first+int64(i))*slice, 0).UTC()
	}

	// Pods collected together share their timestamp: they are added up before the average
	rows, err := h.db.GetConnection().Query(`
		SELECT CAST(strftime('%s', substr(timestamp, 1, 19)) AS INTEGER) / ? AS slice, metric_type, AVG(total), MAX(total)
		FROM (
			SELECT CAST(timestamp AS TEXT) AS timestamp, metric_type, SUM(value) AS total FROM metrics
			WHERE app_id = ? AND metric_type IN ('cpu', 'memory', 'replicas_ready') AND timestamp > datetime('now', ?) AND `+inUTC+`
			GROUP BY timestamp, metric_type)
		GROUP BY slice, metric_type`, slice, id, fmt.Sprintf("-%d seconds", int(durations[0].Seconds())))
	if err != nil {
		respondAppError(w, err)
		return
	}
	defer rows.Close()

	response := models.MetricsResponse{AppName: name, Period: period, Points: points}
	for rows.Next() {
		var index int64
		var metric string
		var average, highest float64
		if err := rows.Scan(&index, &metric, &average, &highest); err != nil {
			respondAppError(w, err)
			return
		}
		if index < first || index > last {
			continue
		}
		point := &points[index-first]
		switch metric {
		case "cpu":
			point.CPUMillicores = &average
			response.Summary.CPUMax = highestOf(response.Summary.CPUMax, highest)
		case "memory":
			point.MemoryBytes = &average
			response.Summary.MemoryMax = highestOf(response.Summary.MemoryMax, highest)
		case "replicas_ready":
			point.Pods = &average
		}
	}
	if err := rows.Err(); err != nil {
		respondAppError(w, err)
		return
	}
	respondJSON(w, response, http.StatusOK)
}

func highestOf(current *float64, value float64) *float64 {
	if current != nil && *current >= value {
		return current
	}
	return &value
}

// healthHistory is the number of checks sent to the dashboard.
const healthHistory = 60

// GetAppHealth returns health check information for a specific app
func (h *AppsHandler) GetAppHealth(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	if _, err := appID(h.db, name); err != nil {
		respondAppError(w, err)
		return
	}
	summary, err := h.db.GetHealthSummary(name, 24*time.Hour)
	if err != nil {
		respondAppError(w, err)
		return
	}
	history, err := h.db.GetHealthCheckHistory(name, 24*time.Hour) // the last check comes first
	if err != nil {
		respondAppError(w, err)
		return
	}

	response := models.HealthResponse{AppName: name, Status: "unknown", History: []models.HealthCheckPoint{}}
	if len(history) > 0 {
		response.Status = history[0].Status
		response.LastCheck = &history[0].CheckedAt
		response.ResponseTime = int(summary.AvgResponseTime)
		response.UptimePercent = &summary.HealthPercentage
		if history[0].StatusCode != nil {
			response.StatusCode = *history[0].StatusCode
		}
	}
	for i, check := range history {
		if i == healthHistory {
			break
		}
		point := models.HealthCheckPoint{Timestamp: check.CheckedAt, Status: check.Status, Error: check.ErrorMessage}
		if check.StatusCode != nil {
			point.StatusCode = *check.StatusCode
		}
		if check.ResponseTime != nil {
			point.ResponseTime = *check.ResponseTime
		}
		response.History = append(response.History, point)
	}
	respondJSON(w, response, http.StatusOK)
}

func respondAppError(w http.ResponseWriter, err error) {
	if errors.Is(err, errUnknownApp) {
		respondError(w, "App not found", http.StatusNotFound)
		return
	}
	log.Printf("Failed to read the database: %v", err)
	respondError(w, "Failed to read the Shipyard database, see the log of the API", http.StatusInternalServerError)
}
