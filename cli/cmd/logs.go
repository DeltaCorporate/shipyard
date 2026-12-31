package cmd

import (
	"fmt"
	"log"
	"os"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	"github.com/spf13/cobra"
)

var logsOptions k8s.LogsOptions

var logsCmd = &cobra.Command{
	Use:   "logs [app-name]",
	Short: "Show application logs",
	Long: `Display the logs of every pod of your application.
Without a name, the app of the paas.yaml in the current directory is used.`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if err := runLogs(args); err != nil {
			log.Fatalf("Failed to show logs: %v", err)
		}
	},
}

func init() {
	logsCmd.Flags().BoolVarP(&logsOptions.Follow, "follow", "f", false, "Follow logs in real-time")
	logsCmd.Flags().Int64VarP(&logsOptions.Tail, "tail", "t", 100, "Number of lines to show per pod, 0 for all")
	logsCmd.Flags().DurationVar(&logsOptions.Since, "since", 0, "Show logs since (e.g., 1h, 30m)")
}

func runLogs(args []string) error {
	if len(args) > 0 {
		client, name, err := locateApp(args[0])
		if err != nil {
			return err
		}
		return client.GetLogs(name, logsOptions, os.Stdout)
	}

	config, err := manifests.LoadConfig("paas.yaml")
	if err != nil {
		return err
	}
	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}
	if os.Getenv("SHIPYARD_NAMESPACE") == "" {
		client = client.InNamespace(config.App.GetNamespace())
	}
	return client.GetLogs(config.App.GetDNSName(), logsOptions, os.Stdout)
}

// locateApp opens a client working in the namespace of a deployed app, and returns the name
// of its resources.
func locateApp(appName string) (*k8s.Client, string, error) {
	client, err := k8s.NewClient()
	if err != nil {
		return nil, "", fmt.Errorf("failed to create k8s client: %w", err)
	}
	db, err := database.NewDB()
	if err != nil {
		return nil, "", err
	}
	defer db.Close()
	return manifests.LocateApp(client, db, appName)
}
