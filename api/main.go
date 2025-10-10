package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/cors"
	"github.com/shipyard/api/handlers"
	"github.com/shipyard/api/middleware"
	"github.com/shipyard/cli/pkg/database"
)

var (
	port   = flag.String("port", "8080", "Port to run the API server on")
	dbPath = flag.String("db", "", "Path to the database file (default: ~/.shipyard/shipyard.db)")
)

func main() {
	flag.Parse()

	// Open database
	db, err := database.NewDB()
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	log.Printf("📊 Connected to database: %s", db.GetPath())

	// Create router
	r := mux.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recovery)

	// API routes
	api := r.PathPrefix("/api").Subrouter()

	// Health check
	api.HandleFunc("/health", handlers.Health).Methods("GET")

	// Apps endpoints
	appsHandler := handlers.NewAppsHandler(db)
	api.HandleFunc("/apps", appsHandler.ListApps).Methods("GET")
	api.HandleFunc("/apps/{name}", appsHandler.GetApp).Methods("GET")
	api.HandleFunc("/apps/{name}/metrics", appsHandler.GetAppMetrics).Methods("GET")
	api.HandleFunc("/apps/{name}/health", appsHandler.GetAppHealth).Methods("GET")

	// Monitoring endpoints
	monitoringHandler := handlers.NewMonitoringHandler(db)
	api.HandleFunc("/monitoring/summary", monitoringHandler.GetSummary).Methods("GET")
	api.HandleFunc("/monitoring/stream", monitoringHandler.StreamMetrics).Methods("GET")

	// Alerts endpoints
	alertsHandler := handlers.NewAlertsHandler(db)
	api.HandleFunc("/alerts", alertsHandler.ListAlerts).Methods("GET")
	api.HandleFunc("/alerts/{id}/resolve", alertsHandler.ResolveAlert).Methods("POST")
	api.HandleFunc("/alerts/{id}/acknowledge", alertsHandler.AcknowledgeAlert).Methods("POST")

	// CORS configuration
	corsHandler := cors.New(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://localhost:3001"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization"},
		AllowCredentials: true,
	})

	// Start server
	addr := fmt.Sprintf(":%s", *port)
	server := &http.Server{
		Addr:         addr,
		Handler:      corsHandler.Handler(r),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	log.Printf("🚀 Shipyard API server starting on http://localhost%s", addr)
	log.Printf("📖 API documentation: http://localhost%s/api/health", addr)

	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}
