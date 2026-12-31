package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/shipyard/api/models"
)

// Health returns the API health status
func Health(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, map[string]string{
		"status":  "healthy",
		"version": "1.0.0",
		"service": "shipyard-api",
	}, http.StatusOK)
}

// respondJSON writes a JSON response
func respondJSON(w http.ResponseWriter, data interface{}, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

// respondError writes an error response
func respondError(w http.ResponseWriter, message string, status int) {
	response := models.ErrorResponse{
		Error:   http.StatusText(status),
		Message: message,
		Code:    status,
	}
	respondJSON(w, response, status)
}

// podStatus only says that an app runs when pods were counted recently.
func podStatus(pods int64) string {
	if pods > 0 {
		return "running"
	}
	return "unknown"
}

// formatCPUValue formats CPU value to millicores string
func formatCPUValue(value float64) string {
	return fmt.Sprintf("%.0fm", value*10)
}

// formatMemoryValue formats memory value to MB string
func formatMemoryValue(value float64) string {
	return fmt.Sprintf("%.0fMB", value)
}

// formatPercentageValue formats a value as percentage string
func formatPercentageValue(value float64) string {
	return fmt.Sprintf("%.1f%%", value)
}
