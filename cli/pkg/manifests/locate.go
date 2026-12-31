package manifests

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
)

// LocateApp finds where an app runs. It returns a client working in its namespace, and the
// name of its resources, which can differ from the app name ("my_app" becomes "my-app").
func LocateApp(client *k8s.Client, db *database.DB, appName string) (*k8s.Client, string, error) {
	app := AppConfig{Name: appName}
	preferred, err := lastNamespace(db, appName)
	if err != nil {
		return nil, "", err
	}
	scoped, err := client.LocateApp(app.GetDNSName(), preferred)
	return scoped, app.GetDNSName(), err
}

// lastNamespace returns the namespace of the last deployment made from this machine, or "".
func lastNamespace(db *database.DB, appName string) (string, error) {
	var configJSON string
	err := db.GetConnection().QueryRow(`
		SELECT d.config_json FROM deployments d JOIN apps a ON a.id = d.app_id
		WHERE a.name = ? ORDER BY d.id DESC LIMIT 1`, appName).Scan(&configJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the last deployment of %s: %w", appName, err)
	}
	var config Config
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return "", fmt.Errorf("failed to read the last deployment of %s: %w", appName, err)
	}
	return config.App.GetNamespace(), nil
}
