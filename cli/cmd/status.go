package cmd

import (
	"fmt"
	"log"
	"os"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show status of deployed applications",
	Long: `Display the status of the applications deployed by Shipyard, in every namespace.
Set SHIPYARD_NAMESPACE to look at a single one.`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := runStatus(); err != nil {
			log.Fatalf("Failed to show status: %v", err)
		}
	},
}

func runStatus() error {
	fmt.Println("📊 Application Status:")

	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}

	return client.ShowStatus(os.Stdout)
}
