# Shipyard API

RESTful API backend for Shipyard web dashboard. Built with Go, exposes monitoring data, metrics, and deployment information from the Shipyard CLI database.

## Features

- 📊 Real-time metrics and monitoring data
- 🔄 Server-Sent Events (SSE) for live updates
- 🚨 Alerts management
- 📱 RESTful endpoints
- 🗄️ SQLite database integration
- 🔐 Local by default, with a token for any other access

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

### Option 2: Compiler puis utiliser le binaire

```bash
go build -o shipyard-api .

# Démarrer l'API
./shipyard-api

# Avec port personnalisé
./shipyard-api -port 9000

# Avec une autre base de données existante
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
Get the state of an app, its configuration and its last deployments. Only the names of the environment variables are given, because their values can be sensitive.

```
GET /api/apps/{name}/metrics?period=1h|24h|7d
```
Get the CPU, memory and ready pods of an app, all pods together. Each point is an average over 1 minute, 15 minutes or 1 hour depending on the period.

```
GET /api/apps/{name}/health
```
Get health check information for an app.

CPU is in millicores (1000 is one core) and memory in bytes. Values are `null` when nothing was collected: metrics come from `shipyard monitor`, and the state of an app counts as unknown after 5 minutes without any.

The status of an app is `running`, `degraded` (some pods are missing), `down`, `stopped` or `unknown`.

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
// EventSource cannot send a token: with SHIPYARD_API_TOKEN, call /api/monitoring/summary regularly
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
│   ├── state.go          # State of the apps, read from the database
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

### Systemd

```ini
[Unit]
Description=Shipyard API Server
After=network.target

[Service]
Type=simple
User=shipyard
# Contains SHIPYARD_API_TOKEN=..., readable by root only
EnvironmentFile=/etc/shipyard-api.env
ExecStart=/usr/local/bin/shipyard-api -host 127.0.0.1 -port 8080
Restart=always

[Install]
WantedBy=multi-user.target
```

## Configuration

| Option | Meaning | Default |
|---|---|---|
| `-host` | Address to listen on | `127.0.0.1` |
| `-port` | Port | `8080` |
| `-db` | Path to another existing database | `~/.shipyard/manifests/shipyard.db` |
| `-origins` | Addresses of the dashboards, separated by commas | `http://localhost:3000,http://localhost:3001` |

`SHIPYARD_API_TOKEN` is an environment variable, so that the token does not show in the list of processes.

## Access

By default, the API only listens on this machine, and refuses requests from web pages that are not in `-origins`.

To open it to other machines, set a token. The API refuses to start without one:

```bash
export SHIPYARD_API_TOKEN=$(openssl rand -hex 32)
./shipyard-api -host 0.0.0.0 -origins https://dashboard.example.com

curl -H "Authorization: Bearer $SHIPYARD_API_TOKEN" http://your-server:8080/api/apps
```

Every request without the token gets a 401, except `/api/health`, which only says that the API runs.

- **Use HTTPS**: over plain HTTP, others on the network can read the token. Put the API behind a reverse proxy such as Caddy or nginx
- **Set the token behind a proxy too**, even with `-host 127.0.0.1`: requests then come from this machine, and the API cannot tell who sent them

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

## License

Part of the Shipyard project, released under the MIT License with the Commons Clause. See [LICENSE](../LICENSE).
