package handlers

import (
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
	"github.com/shipyard/api/models"
	"github.com/shipyard/cli/pkg/database"
)

// AlertsHandler handles alert-related requests
type AlertsHandler struct {
	db *database.DB
}

// NewAlertsHandler creates a new alerts handler
func NewAlertsHandler(db *database.DB) *AlertsHandler {
	return &AlertsHandler{db: db}
}

// ListAlerts returns all active alerts
func (h *AlertsHandler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	alerts, err := activeAlerts(h.db)
	if err != nil {
		respondError(w, "Failed to fetch alerts", http.StatusInternalServerError)
		return
	}
	respondJSON(w, alerts, http.StatusOK)
}

func activeAlerts(db *database.DB) ([]models.Alert, error) {
	rows, err := db.GetAlerts("", true)
	alerts := []models.Alert{}
	for _, row := range rows {
		alerts = append(alerts, models.Alert{
			ID: row.ID, AppName: row.AppName, AlertType: row.AlertType, Threshold: row.Threshold,
			CurrentValue: row.CurrentValue, Severity: row.Severity, Status: row.State(), Message: row.Message,
			CreatedAt: row.CreatedAt, AcknowledgedAt: row.AcknowledgedAt,
		})
	}
	return alerts, err
}

// ResolveAlert marks an alert as resolved
func (h *AlertsHandler) ResolveAlert(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	alertID, err := strconv.ParseInt(vars["id"], 10, 64)
	if err != nil {
		respondError(w, "Invalid alert ID", http.StatusBadRequest)
		return
	}

	if err := h.db.ResolveAlert(alertID); err != nil {
		respondError(w, "Failed to resolve alert", http.StatusInternalServerError)
		return
	}

	respondJSON(w, map[string]string{"message": "Alert resolved"}, http.StatusOK)
}

// AcknowledgeAlert marks an alert as acknowledged
func (h *AlertsHandler) AcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	alertID, err := strconv.ParseInt(vars["id"], 10, 64)
	if err != nil {
		respondError(w, "Invalid alert ID", http.StatusBadRequest)
		return
	}

	if err := h.db.AcknowledgeAlert(alertID); err != nil {
		respondError(w, "Failed to acknowledge alert", http.StatusInternalServerError)
		return
	}

	respondJSON(w, map[string]string{"message": "Alert acknowledged"}, http.StatusOK)
}
