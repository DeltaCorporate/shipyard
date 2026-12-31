package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shipyard/cli/pkg/config"
	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	"github.com/spf13/cobra"
)

var (
	deleteAll     bool
	forceDelete   bool
	confirmDelete bool
	forgetApp     bool
)

var deleteCmd = &cobra.Command{
	Use:   "delete [app-name]",
	Short: "Delete an application and all its resources",
	Long: `Delete an application and clean up all associated resources:
- Kubernetes resources (deployment, service, routes, secrets, etc.)
- Local manifest files
- Database entries

When the cluster cannot be cleaned up, or does not have the app, local files and history
are kept. Use --forget to drop them when the app no longer exists.

Examples:
  shipyard delete                    # Delete current app (from paas.yaml)
  shipyard delete hello-world       # Delete specific app
  shipyard delete --all             # Delete all apps
  shipyard delete --force           # Skip confirmation prompts
  shipyard delete old-app --forget  # Only drop local files and history`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if err := runDelete(args); err != nil {
			fmt.Fprintf(os.Stderr, "❌ Deletion failed: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	rootCmd.AddCommand(deleteCmd)
	deleteCmd.Flags().BoolVar(&deleteAll, "all", false, "Delete all applications")
	deleteCmd.Flags().BoolVar(&forceDelete, "force", false, "Force deletion without confirmation")
	deleteCmd.Flags().BoolVar(&confirmDelete, "yes", false, "Automatically confirm deletion")
	deleteCmd.Flags().BoolVar(&forgetApp, "forget", false, "Only drop local files and history, without looking at the cluster")
}

func runDelete(args []string) error {
	if deleteAll && len(args) > 0 {
		return errors.New("give an app name or --all, not both")
	}

	db, err := database.NewDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if deleteAll && forgetApp {
		return errors.New("--forget needs one app name")
	}

	var appName, namespace string
	if len(args) > 0 {
		appName = args[0]
	} else if !deleteAll {
		paas, err := manifests.LoadConfig("paas.yaml")
		if err != nil {
			return err
		}
		appName, namespace = paas.App.Name, paas.App.GetNamespace()
	}
	confirmed := forceDelete || confirmDelete
	if forgetApp {
		return forget(db, appName, confirmed)
	}

	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}
	if deleteAll {
		return deleteAllApps(client, db)
	}
	return deleteApp(client, db, appName, namespace, confirmed)
}

// appManifestDir returns the directory of the manifests of an app, and whether it exists.
func appManifestDir(appName string) (string, bool, error) {
	// The name becomes a directory to remove
	if appName == "" || appName == "." || appName == ".." || strings.ContainsAny(appName, `/\`) {
		return "", false, fmt.Errorf("invalid app name %q", appName)
	}
	appsDir, err := config.GetAppsDir()
	if err != nil {
		return "", false, err
	}
	dir := filepath.Join(appsDir, appName)
	_, err = os.Stat(dir)
	return dir, err == nil, nil
}

// deleteApp deletes an app from the cluster, then from this machine. namespace is the one of
// paas.yaml, or "" when the user only gave a name.
func deleteApp(client *k8s.Client, db *database.DB, appName, namespace string, confirmed bool) error {
	manifestDir, hasFiles, err := appManifestDir(appName)
	if err != nil {
		return err
	}
	target, err := manifests.LocateForDeletion(client, db, appName, namespace, hasFiles)
	if err != nil {
		return err
	}

	if target.Client == nil {
		fmt.Printf("ℹ️  %s was never deployed from this machine, and does not run on %s\n", appName, client.Server())
		return forget(db, appName, confirmed)
	}

	namespace = target.Client.Namespace()
	if !target.Running {
		fmt.Printf("ℹ️  %s is not running any more: cleaning up what is left of it\n", appName)
	}
	local := "Local manifest files, database entries and deployment history"
	if !target.ForgetLocal {
		local = "Nothing on this machine: its files and history also cover the app of another namespace"
	}
	question := fmt.Sprintf(`⚠️  This will permanently delete the application '%s' and all its resources:
   - Kubernetes deployment, service, routes and secrets in namespace '%s' of %s
   - %s

Are you sure you want to continue? [y/N]: `, appName, namespace, client.Server(), local)
	if !confirmed {
		if ok, err := confirm(question); err != nil || !ok {
			return err
		}
	}

	fmt.Printf("☸️  Deleting Kubernetes resources for %s in namespace %s...\n", appName, namespace)
	if err := target.Client.DeleteApp(appName, target.Name); err != nil {
		return fmt.Errorf("%w\nLocal files and history are kept: run the command again", err)
	}
	namespaceGone, err := target.Client.DeleteAppNamespace(target.Name)
	if err != nil {
		return fmt.Errorf("%w\nLocal files and history are kept: run the command again", err)
	}

	if target.ForgetLocal {
		if err := deleteLocal(db, appName, manifestDir, namespace, namespaceGone); err != nil {
			return fmt.Errorf("%w\nThe app is deleted from the cluster. Finish with: shipyard delete %s --forget", err, appName)
		}
	}
	fmt.Printf("✅ Successfully deleted app: %s\n", appName)
	if len(target.Elsewhere) > 0 {
		fmt.Printf("⚠️  An app with this name also runs in %s. To delete it, set SHIPYARD_NAMESPACE to its namespace.\n",
			strings.Join(target.Elsewhere, ", "))
	}
	return nil
}

// forget drops what this machine knows about an app.
func forget(db *database.DB, appName string, confirmed bool) error {
	manifestDir, _, err := appManifestDir(appName)
	if err != nil {
		return err
	}
	names, err := knownApps(db)
	if err != nil {
		return err
	}
	known := false
	for _, name := range names {
		known = known || name == appName
	}
	if !known {
		return fmt.Errorf("this machine does not know app %s", appName)
	}
	if !confirmed {
		ok, err := confirm(fmt.Sprintf(
			"⚠️  This will drop the manifests, domains and deployment history of '%s' from this machine. If it still runs, it keeps running. Continue? [y/N]: ", appName))
		if err != nil || !ok {
			return err
		}
	}
	if err := deleteLocal(db, appName, manifestDir, "", false); err != nil {
		return err
	}
	fmt.Printf("✅ Forgot app: %s\n", appName)
	return nil
}

func deleteLocal(db *database.DB, appName, manifestDir, namespace string, namespaceGone bool) error {
	if err := deleteLocalFiles(appName, manifestDir, namespace, namespaceGone); err != nil {
		return err
	}
	if err := manifests.NewVersionManagerWithDB(appName, db).DeleteApp(); err != nil {
		return fmt.Errorf("failed to clean database: %w", err)
	}
	return nil
}

func deleteAllApps(client *k8s.Client, db *database.DB) error {
	names, err := knownApps(db)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		fmt.Println("ℹ️  No apps found to delete")
		return nil
	}
	if !forceDelete && !confirmDelete {
		ok, err := confirm(fmt.Sprintf(
			"⚠️  This will delete %d applications and their data from %s: %s. Are you sure? [y/N]: ",
			len(names), client.Server(), strings.Join(names, ", ")))
		if err != nil || !ok {
			return err
		}
	}

	var failed []error
	for _, name := range names {
		if err := deleteApp(client, db, name, "", true); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
		}
	}
	fmt.Printf("%d of %d applications deleted\n", len(names)-len(failed), len(names))
	return errors.Join(failed...)
}

// knownApps lists the apps of this machine: those in the database and those with manifests.
func knownApps(db *database.DB) ([]string, error) {
	found := map[string]bool{}
	rows, err := db.GetConnection().Query("SELECT name FROM apps")
	if err != nil {
		return nil, fmt.Errorf("failed to list apps: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("failed to list apps: %w", err)
		}
		found[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list apps: %w", err)
	}

	appsDir, err := config.GetAppsDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(appsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to read manifests directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			found[entry.Name()] = true
		}
	}

	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// confirm asks a question. Without anybody to answer, as in a pipeline, it returns an error:
// the caller must not believe that the work is done.
func confirm(question string) (bool, error) {
	fmt.Print(question)
	response, err := bufio.NewReader(os.Stdin).ReadString('\n')
	response = strings.TrimSpace(strings.ToLower(response))
	if err != nil && response == "" {
		return false, errors.New("nobody confirmed: use --yes to skip the question")
	}
	if response != "y" && response != "yes" {
		fmt.Println("❌ Cancelled")
		return false, nil
	}
	return true, nil
}

// deleteLocalFiles removes the manifests of an app, and the shared files that only it used.
func deleteLocalFiles(appName, manifestDir, namespace string, namespaceGone bool) error {
	sharedDir, err := config.GetSharedDir()
	if err != nil {
		return err
	}

	var files []string
	if namespaceGone {
		files = append(files, filepath.Join(sharedDir, manifests.NamespaceFile(namespace)))
	}

	domainManager, err := domains.NewManager()
	if err != nil {
		return fmt.Errorf("failed to create domain manager: %w", err)
	}
	defer domainManager.Close()
	appDomains, err := domainManager.GetDomainsForApp(appName)
	if err != nil {
		return fmt.Errorf("failed to get domains for app %s: %w", appName, err)
	}
	for _, domain := range appDomains {
		// The next deploy of another app of this base domain writes the file again.
		files = append(files, filepath.Join(sharedDir, domain.BaseDomain+".yaml"))
	}

	for _, file := range files {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove %s: %w", file, err)
		}
	}
	if err := os.RemoveAll(manifestDir); err != nil {
		return fmt.Errorf("failed to remove directory %s: %w", manifestDir, err)
	}
	return nil
}
