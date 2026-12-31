# Shipyard API

RESTful API backend for Shipyard web dashboard. Built with Go, exposes monitoring data, metrics, and deployment information from the Shipyard CLI database.

## Features

- 📊 Real-time metrics and monitoring data
- 🔄 Server-Sent Events (SSE) for live updates
- 🚨 Alerts management
- 📱 RESTful endpoints
- 🗄️ SQLite database integration
- 🔐 CORS enabled for web dashboard

## Quick Start

### Option 1: Using Scripts (Recommandé)

```bash
# Démarrer l'API avec logs
./start-api.sh

# Voir les logs en temps réel (dans un autre terminal)
./logs-api.sh

# Arrêter l'API
./stop-api.sh
```

### Option 2: Utiliser le binaire directement

```bash
# Démarrer l'API
./shipyard-api

# Avec port personnalisé
./shipyard-api -port 9000

# Avec base de données personnalisée
./shipyard-api -db /path/to/shipyard.db
```

### Option 3: Compiler et exécuter avec Go

```bash
# Download dependencies
go mod download

# Run the API server
go run main.go

# Build binary
go build -o shipyard-api .
```

The API will be available at `http://localhost:8080`

### Vérifier que l'API fonctionne

```bash
# Test health endpoint
curl http://localhost:8080/api/health

# Test apps endpoint
curl http://localhost:8080/api/apps
```

## API Endpoints

### Health Check
```
GET /api/health
```

Returns API health status.

### Applications

```
GET /api/apps
```
List all deployed applications.

```
GET /api/apps/{name}
```
Get detailed information about a specific app.

```
GET /api/apps/{name}/metrics?period=1h|24h|7d
```
Get metrics for an app (CPU, memory, pods).

```
GET /api/apps/{name}/health
```
Get health check information for an app.

### Monitoring

```
GET /api/monitoring/summary
```
Get overall monitoring dashboard data (apps, pods, alerts, deployments).

```
GET /api/monitoring/stream
```
Server-Sent Events stream for real-time metrics updates.

### Alerts

```
GET /api/alerts
```
List all active alerts.

```
POST /api/alerts/{id}/resolve
```
Mark an alert as resolved.

```
POST /api/alerts/{id}/acknowledge
```
Mark an alert as acknowledged.

## Response Format

### Success Response
```json
{
  "field": "value"
}
```

### Error Response
```json
{
  "error": "Internal Server Error",
  "message": "Detailed error message",
  "code": 500
}
```

## Server-Sent Events (SSE)

The `/api/monitoring/stream` endpoint provides real-time updates:

```javascript
const eventSource = new EventSource('http://localhost:8080/api/monitoring/stream');

eventSource.onmessage = (event) => {
  const apps = JSON.parse(event.data);
  console.log('Real-time update:', apps);
};
```

## Project Structure

```
api/
├── main.go                # Entry point
├── handlers/
│   ├── apps.go           # Applications endpoints
│   ├── monitoring.go     # Monitoring & SSE
│   ├── alerts.go         # Alerts management
│   └── utils.go          # Helper functions
├── middleware/
│   └── middleware.go     # Logging & recovery
└── models/
    └── models.go         # API response models
```

## Building

```bash
# Build binary
go build -o shipyard-api .

# Run binary
./shipyard-api

# Build for production
go build -ldflags="-s -w" -o shipyard-api .
```

## Deployment

### Docker

```dockerfile
FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY go.* ./
RUN go mod download
COPY . .
RUN go build -ldflags="-s -w" -o shipyard-api .

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/shipyard-api .
EXPOSE 8080
CMD ["./shipyard-api"]
```

### Systemd

```ini
[Unit]
Description=Shipyard API Server
After=network.target

[Service]
Type=simple
User=shipyard
ExecStart=/usr/local/bin/shipyard-api -port 8080
Restart=always

[Install]
WantedBy=multi-user.target
```

## Configuration

Environment variables:

```bash
# Port (default: 8080)
PORT=8080

# Database path (default: ~/.shipyard/shipyard.db)
DB_PATH=/path/to/shipyard.db
```

## Development

```bash
# Run with auto-reload (requires air)
air

# Run tests
go test ./...

# Format code
go fmt ./...
```

## Dependencies

- [gorilla/mux](https://github.com/gorilla/mux) - HTTP router
- [rs/cors](https://github.com/rs/cors) - CORS middleware
- shipyard/cli - Reuses database and monitoring logic

## CORS Configuration

The API allows requests from:
- `http://localhost:3000`
- `http://localhost:3001`

Add more origins in `main.go` if needed.

## License

Part of the Shipyard project, released under the MIT License with the Commons Clause. See [LICENSE](../LICENSE).
