package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/shipyard/api/models"
	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/names"
)

// recent is how old metrics can be to describe the present.
const recent = 5 * time.Minute

// inUTC leaves out the metrics of v0.0.57, stored in local time: SQLite compares dates as text,
// so they would pass for newer ones.
const inUTC = "timestamp LIKE '% +0000 %'"

var errUnknownApp = errors.New("app not found")

// deployedConfig is the part of paas.yaml that the dashboard shows, as the CLI stores it.
type deployedConfig struct {
	App struct {
		Port      int
		Namespace string
	}
	Resources struct{ CPU, Memory string }
	Scaling   struct{ Min, Max, TargetCPU int }
	Health    struct {
		Liveness  struct{ Path string }
		Readiness struct{ Path string }
	}
	Service struct{ Type string }
	CICD    struct{ Enabled bool }
	Env     map[string]string
}

func appID(db *database.DB, name string) (int64, error) {
	var id int64
	err := db.GetConnection().QueryRow("SELECT id FROM apps WHERE name = ?", name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errUnknownApp
	}
	return id, err
}

func appNames(db *database.DB) ([]string, error) {
	return queryStrings(db, "SELECT name FROM apps ORDER BY name")
}

func queryStrings(db *database.DB, query string, args ...interface{}) ([]string, error) {
	rows, err := db.GetConnection().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func listApps(db *database.DB) ([]models.AppSummary, error) {
	names, err := appNames(db)
	if err != nil {
		return nil, err
	}
	apps := []models.AppSummary{}
	for _, name := range names {
		app, _, err := describeApp(db, name)
		if errors.Is(err, errUnknownApp) {
			continue // deleted in the meantime
		}
		if err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, nil
}

// describeApp returns the state of an app at the last collection, and its last working deployment.
func describeApp(db *database.DB, name string) (models.AppSummary, deployedConfig, error) {
	app := models.AppSummary{Name: name, HealthStatus: "unknown"}
	var config deployedConfig
	id, err := appID(db, name)
	if err != nil {
		return app, config, err
	}

	var configJSON, deployedAt string
	err = db.GetConnection().QueryRow(`
		SELECT image, version, config_json, CAST(deployed_at AS TEXT) FROM deployments
		WHERE app_id = ? ORDER BY status = 'success' DESC, id DESC LIMIT 1`, id).
		Scan(&app.Image, &app.Version, &configJSON, &deployedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return app, config, err
	}
	if err == nil {
		if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
			log.Printf("The configuration of %s is not readable: %v", name, err) // the other apps still show
		}
		date, err := database.ParseDate(deployedAt)
		if err != nil {
			return app, config, err
		}
		app.LastDeployed = &date
		app.Namespace = config.App.Namespace
		if app.Namespace == "" {
			app.Namespace = name
		}
		app.Namespace = names.DNS(app.Namespace)
	}

	if err := readLatestMetrics(db, id, &app); err != nil {
		return app, config, err
	}
	app.Status = appStatus(app.Replicas, app.DesiredReplicas)

	if check, err := db.GetLatestHealthCheck(name); err == nil && time.Since(check.CheckedAt) < recent {
		app.HealthStatus = check.Status
	}
	return app, config, nil
}

// readLatestMetrics adds up the pods of the last collection. Values too old stay empty.
func readLatestMetrics(db *database.DB, id int64, app *models.AppSummary) error {
	since := fmt.Sprintf("-%d seconds", int(recent.Seconds()))
	for _, latest := range []struct {
		metric, with string // read at the last collection that has the metric `with`
		target       **float64
	}{
		// Every collection counts the pods, even when none is left to use CPU and memory
		{"cpu", "pods", &app.CPUMillicores}, {"memory", "pods", &app.MemoryBytes},
		{"replicas_ready", "replicas_ready", &app.Replicas},
		{"replicas_desired", "replicas_desired", &app.DesiredReplicas},
	} {
		var value sql.NullFloat64
		err := db.GetConnection().QueryRow(`
			SELECT SUM(value) FROM metrics WHERE app_id = ? AND metric_type = ? AND timestamp = (
				SELECT MAX(timestamp) FROM metrics
				WHERE app_id = ? AND metric_type = ? AND timestamp > datetime('now', ?) AND `+inUTC+`)`,
			id, latest.metric, id, latest.with, since).Scan(&value)
		if err != nil {
			return err
		}
		if value.Valid {
			*latest.target = &value.Float64
		}
	}

	var collectedAt sql.NullString
	err := db.GetConnection().QueryRow(
		"SELECT CAST(MAX(timestamp) AS TEXT) FROM metrics WHERE app_id = ? AND "+inUTC, id).Scan(&collectedAt)
	if err != nil || !collectedAt.Valid {
		return err
	}
	date, err := database.ParseDate(collectedAt.String)
	app.CollectedAt = &date
	return err
}

// appStatus compares the ready pods with the wanted ones, when both were counted recently.
func appStatus(ready, desired *float64) string {
	switch {
	case ready == nil:
		return "unknown"
	case desired != nil && *desired == 0:
		return "stopped"
	case *ready == 0:
		return "down"
	case desired != nil && *ready < *desired:
		return "degraded"
	}
	return "running"
}

// listDeployments returns the last deployments, of one app or of all of them.
func listDeployments(db *database.DB, app string, limit int) ([]models.Deployment, error) {
	rows, err := db.GetConnection().Query(`
		SELECT a.name, d.version, d.image, d.status, COALESCE(d.rollback_to_version, ''),
			COALESCE(d.error_message, ''), CAST(d.deployed_at AS TEXT)
		FROM deployments d JOIN apps a ON a.id = d.app_id
		WHERE ? = '' OR a.name = ? ORDER BY d.id DESC LIMIT ?`, app, app, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deployments := []models.Deployment{}
	for rows.Next() {
		var d models.Deployment
		var deployedAt string
		if err := rows.Scan(&d.AppName, &d.Version, &d.Image, &d.Status, &d.RollbackTo, &d.Error, &deployedAt); err != nil {
			return nil, err
		}
		if d.DeployedAt, err = database.ParseDate(deployedAt); err != nil {
			return nil, err
		}
		deployments = append(deployments, d)
	}
	return deployments, rows.Err()
}
