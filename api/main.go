package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/cors"
	"github.com/shipyard/api/handlers"
	"github.com/shipyard/api/middleware"
	"github.com/shipyard/cli/pkg/database"
)

const tokenVariable = "SHIPYARD_API_TOKEN"

var (
	host    = flag.String("host", "127.0.0.1", "Address to listen on. Any other than this machine requires "+tokenVariable)
	port    = flag.String("port", "8080", "Port to run the API server on")
	dbPath  = flag.String("db", "", "Path to an existing database file (default: ~/.shipyard/manifests/shipyard.db)")
	origins = flag.String("origins", "http://localhost:3000,http://localhost:3001", "Web addresses of the dashboards allowed to call the API, separated by commas")
)

func main() {
	flag.Parse()

	token := strings.TrimSpace(os.Getenv(tokenVariable))
	*host = strings.Trim(*host, "[]") // IPv6 addresses are often written so
	if err := checkToken(*host, token); err != nil {
		log.Fatal(err)
	}
	allowed, err := parseOrigins(*origins)
	if err != nil {
		log.Fatal(err)
	}

	db, err := openDatabase(*dbPath)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()
	log.Printf("📊 Connected to database: %s", db.GetPath())

	addr := net.JoinHostPort(*host, *port)
	server := &http.Server{
		Addr:         addr,
		Handler:      newHandler(db, token, allowed),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	log.Printf("🚀 Shipyard API server starting on http://%s", addr)
	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}

// checkToken refuses to open the API to other machines without a real token.
func checkToken(host, token string) error {
	if token == "" && !middleware.IsLoopback(host) {
		return fmt.Errorf("other machines can reach %q: set %s first, for example to the output of: openssl rand -hex 32", host, tokenVariable)
	}
	if token != "" && len(token) < 16 {
		return fmt.Errorf("%s is too short: use at least 16 characters", tokenVariable)
	}
	return nil
}

// parseOrigins refuses "*": any web page could then call the API.
func parseOrigins(list string) ([]string, error) {
	var origins []string
	for _, origin := range strings.Split(list, ",") {
		origin = strings.TrimSuffix(strings.TrimSpace(origin), "/")
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || strings.Contains(origin, "*") || parsed.Host == "" || parsed.Scheme+"://"+parsed.Host != origin {
			return nil, fmt.Errorf("-origins: %q is not an address such as https://dashboard.example.com", origin)
		}
		origin = strings.ToLower(origin)
		// Browsers leave out the default port
		if parsed.Scheme == "https" {
			origin = strings.TrimSuffix(origin, ":443")
		} else {
			origin = strings.TrimSuffix(origin, ":80")
		}
		origins = append(origins, origin)
	}
	return origins, nil
}

func openDatabase(path string) (*database.DB, error) {
	if path == "" {
		return database.NewDB()
	}
	return database.OpenDB(path)
}

// newHandler creates the API. Without token, it only answers to this machine.
func newHandler(db *database.DB, token string, origins []string) http.Handler {
	// Create router
	r := mux.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recovery)

	// Health check, without token: probes and load balancers need it, and it reveals nothing
	r.HandleFunc("/api/health", handlers.Health).Methods("GET")

	// API routes
	api := r.PathPrefix("/api").Subrouter()
	if token != "" {
		api.Use(middleware.RequireToken(token))
	} else {
		api.Use(middleware.LocalOnly(origins))
	}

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
		AllowOriginFunc: func(origin string) bool { // an empty list would allow everyone
			for _, allowed := range origins {
				if origin == allowed {
					return true
				}
			}
			return false
		},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Content-Type", "Authorization"},
	})

	return corsHandler.Handler(r)
}
