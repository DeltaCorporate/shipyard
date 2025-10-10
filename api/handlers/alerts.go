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
	// Get active alerts with app names via JOIN
	conn := h.db.GetConnection()
	rows, err := conn.Query(`
		SELECT al.id, a.name, al.alert_type, al.threshold, al.current_value,
		       al.severity, al.status, al.message, al.created_at
		FROM alerts al
		JOIN apps a ON al.app_id = a.id
		WHERE al.status = 'active'
		ORDER BY
			CASE al.severity
				WHEN 'critical' THEN 1
				WHEN 'warning' THEN 2
				WHEN 'info' THEN 3
			END,
			al.created_at DESC
	`)
	if err != nil {
		respondError(w, "Failed to fetch alerts", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var response []models.Alert
	for rows.Next() {
		var alert models.Alert
		if err := rows.Scan(
			&alert.ID,
			&alert.AppName,
			&alert.AlertType,
			&alert.Threshold,
			&alert.CurrentValue,
			&alert.Severity,
			&alert.Status,
			&alert.Message,
			&alert.CreatedAt,
		); err != nil {
			continue
		}
		response = append(response, alert)
	}

	respondJSON(w, response, http.StatusOK)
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
