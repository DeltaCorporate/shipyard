package cmd

import (
	"fmt"
	"log"
	"os"

	"github.com/shipyard/cli/pkg/manifests"
	"github.com/spf13/cobra"
)

var validateCmd = &cobra.Command{
	Use:   "validate [file]",
	Short: "Check paas.yaml without deploying",
	Long: `Check paas.yaml, or another file, without contacting the cluster.
Exits with code 2 and lists every problem when the file is not valid.`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		file := "paas.yaml"
		if len(args) > 0 {
			file = args[0]
		}
		if _, err := loadValidConfig(file); err != nil {
			log.Print(err)
			os.Exit(ExitCode(err))
		}
		fmt.Printf("✅ %s is valid\n", file)
	},
}

// loadValidConfig loads a valid configuration and prints its warnings.
func loadValidConfig(file string) (*manifests.Config, error) {
	config, warnings, err := manifests.LoadValidConfig(file)
	if err != nil {
		return nil, configError{err}
	}
	for _, warning := range warnings {
		fmt.Printf("⚠️  %s\n", warning)
	}
	return config, nil
}
