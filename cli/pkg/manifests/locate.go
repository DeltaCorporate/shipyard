package manifests

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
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
	namespaces, err := deployedNamespaces(db, appName)
	if err != nil || len(namespaces) == 0 {
		return "", err
	}
	return namespaces[0], nil
}

// deployedNamespaces returns the namespaces where this machine deployed an app, last one first.
func deployedNamespaces(db *database.DB, appName string) ([]string, error) {
	rows, err := db.GetConnection().Query(`
		SELECT d.config_json FROM deployments d JOIN apps a ON a.id = d.app_id
		WHERE a.name = ? ORDER BY d.id DESC`, appName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the deployments of %s: %w", appName, err)
	}
	defer rows.Close()
	var namespaces []string
	for rows.Next() {
		var configJSON string
		var config Config
		if err := rows.Scan(&configJSON); err != nil {
			return nil, fmt.Errorf("failed to read the deployments of %s: %w", appName, err)
		}
		if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
			return nil, fmt.Errorf("failed to read the deployments of %s: %w", appName, err)
		}
		if namespace := config.App.GetNamespace(); !contains(namespaces, namespace) {
			namespaces = append(namespaces, namespace)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the deployments of %s: %w", appName, err)
	}
	return namespaces, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// canForget tells whether the local history of an app can go with the app of a namespace: this
// machine deployed it there, and what it deployed to other namespaces no longer runs.
// seen are the namespaces where we could look, or nil for all of them.
func canForget(deployed []string, namespace string, elsewhere, seen []string) bool {
	if len(deployed) == 0 {
		return true
	}
	for _, other := range deployed {
		if other != namespace && (contains(elsewhere, other) || (seen != nil && !contains(seen, other))) {
			return false
		}
	}
	return contains(deployed, namespace)
}

// DeletionTarget is what the delete command works on.
type DeletionTarget struct {
	Client      *k8s.Client // working in the namespace of the app, nil when there is nothing in the cluster
	Name        string      // name of the resources
	Running     bool        // false when only leftovers remain
	Elsewhere   []string    // other namespaces with an app of the same name
	ForgetLocal bool        // the local files and history are those of this app
}

// LocateForDeletion finds the app to delete. Deleting the app of someone else, or the history
// of an app that still runs, cannot be undone: when in doubt, it returns an error. expected is
// the namespace of paas.yaml, or "" when the user only gave a name. hasFiles tells that this
// machine has manifests of the app.
func LocateForDeletion(client *k8s.Client, db *database.DB, appName, expected string, hasFiles bool) (*DeletionTarget, error) {
	app := AppConfig{Name: appName}
	name := app.GetDNSName()
	known, err := checkLocalNames(db, appName, name)
	if err != nil {
		return nil, err
	}
	known = known || hasFiles
	if !known && expected == "" && name != appName {
		return nil, fmt.Errorf("%w: %s. Did you mean %s?", k8s.ErrAppNotFound, appName, name)
	}
	deployed, err := deployedNamespaces(db, appName)
	if err != nil {
		return nil, err
	}
	last := ""
	if len(deployed) > 0 {
		last = deployed[0]
	}

	var seen []string
	forced := os.Getenv("SHIPYARD_NAMESPACE")
	found, err := client.FindApp(name)
	if k8serrors.IsForbidden(err) && forced != "" {
		// Users limited to some namespaces have to name it
		seen = []string{forced}
		found, err = client.InNamespace(forced).FindAppHere(name)
	}
	if err != nil {
		return nil, err
	}
	namespace, err := unfinishedDeletion(client, name, expected, forced, found)
	if err == nil && namespace == "" {
		namespace, err = deletionNamespace(appName, found, last, expected, forced, known)
	}
	if err != nil {
		return nil, err
	}

	target := &DeletionTarget{Name: name}
	for _, other := range found {
		if other == namespace {
			target.Running = true
		} else {
			target.Elsewhere = append(target.Elsewhere, other)
		}
	}
	target.ForgetLocal = canForget(deployed, namespace, target.Elsewhere, seen)
	if namespace == "" {
		return target, nil
	}
	target.Client = client.InNamespace(namespace)
	if !target.Running {
		// Leftovers prove that this is the right cluster, and that a delete stopped halfway
		leftovers, err := target.Client.HasLeftovers(name)
		if err != nil {
			return nil, err
		}
		if !leftovers {
			return nil, fmt.Errorf("%w: nothing of %s in namespace %s of %s. Check that this is the right cluster. "+
				"If the app no longer exists, forget it with: shipyard delete %s --forget",
				k8s.ErrAppNotFound, appName, namespace, client.Server(), appName)
		}
	}
	return target, nil
}

// unfinishedDeletion returns the namespace that the user named, when the app no longer runs in it
// but something is left. Another machine may have started to delete it.
func unfinishedDeletion(client *k8s.Client, name, expected, forced string, found []string) (string, error) {
	named := forced
	if named == "" {
		named = expected
	}
	if named == "" {
		return "", nil
	}
	if contains(found, named) {
		return "", nil
	}
	leftovers, err := client.InNamespace(named).HasLeftovers(name)
	if err != nil || !leftovers {
		return "", err
	}
	return named, nil
}

// checkLocalNames tells whether this machine knows the app. It returns an error if another
// local app has the same name in the cluster, as "my_app" and "my-app" do.
func checkLocalNames(db *database.DB, appName, name string) (bool, error) {
	rows, err := db.GetConnection().Query("SELECT name FROM apps")
	if err != nil {
		return false, fmt.Errorf("failed to list apps: %w", err)
	}
	defer rows.Close()
	known, other := false, ""
	for rows.Next() {
		var app AppConfig
		if err := rows.Scan(&app.Name); err != nil {
			return false, fmt.Errorf("failed to list apps: %w", err)
		}
		if app.Name == appName {
			known = true
		} else if app.GetDNSName() == name {
			other = app.Name
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("failed to list apps: %w", err)
	}
	if known && other != "" {
		return false, fmt.Errorf("%s and %s are the same app in the cluster (%s). "+
			"Drop the history of the one you do not use with: shipyard delete <name> --forget", appName, other, name)
	}
	return known, nil
}

// deletionNamespace chooses the namespace to delete the app from. found are those where it runs,
// last is the one of the last deployment made from this machine, forced is SHIPYARD_NAMESPACE.
// It returns "" for an app that was never deployed from here.
func deletionNamespace(appName string, found []string, last, expected, forced string, known bool) (string, error) {
	wanted := forced
	if wanted == "" {
		wanted = expected
	}
	if wanted == "" {
		wanted = last
	}
	if wanted == "" {
		switch {
		case known && len(found) == 0:
			return "", nil
		case len(found) == 0:
			return "", fmt.Errorf("%w: %s", k8s.ErrAppNotFound, appName)
		default:
			return "", fmt.Errorf("app %s was not deployed from this machine, but runs in %s: confirm the one to delete with SHIPYARD_NAMESPACE",
				appName, strings.Join(found, ", "))
		}
	}

	if contains(found, wanted) {
		return wanted, nil
	}
	if len(found) > 0 && !(forced != "" && forced == last) {
		return "", fmt.Errorf("app %s does not run in namespace %s, but in %s, maybe for someone else: confirm the one to delete with SHIPYARD_NAMESPACE",
			appName, wanted, strings.Join(found, ", "))
	}
	if wanted == last {
		return wanted, nil
	}
	if known && last == "" && forced == "" {
		return "", nil
	}
	return "", fmt.Errorf("%w: %s in namespace %s", k8s.ErrAppNotFound, appName, wanted)
}
