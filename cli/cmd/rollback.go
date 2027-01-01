package cmd

import (
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	"github.com/spf13/cobra"
)

var rollbackCmd = &cobra.Command{
	Use:   "rollback [version|image-tag]",
	Short: "Rollback to a previous deployment version",
	Long: `Rollback your application to a previous deployment version: its exact image, and the
configuration that it had. Only the secrets are those of paas.yaml, because the history does not
keep them.

You can specify either a version (e.g., v1634567890) or an image tag (e.g., v1.2.3).
If no version is specified, it will show an interactive list of deployments.
In a script, --previous chooses the last one that worked before the latest deployment.`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if rollbackPrevious && len(args) > 0 {
			log.Fatal("Rollback failed: give a version or --previous, not both")
		}
		if rollbackPrevious || len(args) > 0 {
			identifier := ""
			if len(args) > 0 {
				identifier = args[0]
			}
			if err := runRollback(identifier); err != nil {
				fail("Rollback failed", err)
			}
		} else {
			// Interactive mode when no version specified
			if err := runRollbackInteractive(); err != nil {
				fail("Rollback failed", err)
			}
		}
	},
}

var (
	rollbackPrevious bool
	rollbackFile     string
)

func init() {
	rollbackCmd.Flags().StringVarP(&rollbackFile, "file", "f", "paas.yaml", "Configuration file")
	rollbackCmd.Flags().BoolVar(&rollbackPrevious, "previous", false, "Rollback to the last deployment that worked before the latest one, without questions")
}

// runRollback goes back to a version or an image tag, or to the previous version for "".
func runRollback(targetIdentifier string) error {
	fmt.Println("🔄 Starting rollback...")

	// It gives the name, the namespace and the secrets of the app
	config, err := loadValidConfig(rollbackFile)
	if err != nil {
		return err
	}

	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}

	// Load version manager
	versionManager := manifests.NewVersionManager(config.App.Name)

	var targetVersion *manifests.DeploymentVersion

	if targetIdentifier == "" {
		// "Previous" means nothing if someone deployed from another machine since then
		running, err := client.RunningVersion(config.App.GetDNSName(), config.App.GetNamespace())
		if err != nil {
			return err
		}
		if running != "" {
			if _, err := versionManager.GetVersionByIdentifier(running); err != nil {
				return fmt.Errorf("the cluster runs %s, which was not deployed from this machine: give a version instead of --previous", running)
			}
		}
		targetVersion, err = versionManager.PreviousVersion()
		if err != nil {
			return err
		}
	} else {
		// Specific version requested
		fmt.Printf("🔍 Looking for version: %s\n", targetIdentifier)
		targetVersion, err = versionManager.GetVersionByIdentifier(targetIdentifier)
		if err != nil {
			return fmt.Errorf("failed to find version %s: %w", targetIdentifier, err)
		}
	}

	// Confirm rollback
	fmt.Printf("🎯 Rolling back to:\n")
	fmt.Printf("   Version: %s\n", targetVersion.Version)
	fmt.Printf("   Image: %s\n", targetVersion.Image)
	fmt.Printf("   Deployed: %s\n", targetVersion.Timestamp.Local().Format("2006-01-02 15:04:05"))

	if _, exact := targetVersion.PinnedImage(); !exact {
		fmt.Printf("⚠️  The digest of this image is not known: if its tag moved since then, the image is another one\n")
	}
	config, err = targetVersion.RestoredConfig(config)
	if err != nil {
		return err
	}

	// Create new deployment version for the rollback
	newVersionManager := manifests.NewVersionManager(config.App.Name)
	rollbackVersion, err := newVersionManager.GenerateVersion(config)
	if err != nil {
		return fmt.Errorf("failed to create rollback version: %w", err)
	}

	// Mark this as a rollback
	rollbackVersion.RollbackTo = targetVersion.Version

	// Save the rollback version
	if err := newVersionManager.SaveVersion(rollbackVersion); err != nil {
		return fmt.Errorf("failed to save rollback version: %w", err)
	}

	// Generate manifests with rollback version
	generator := manifests.NewGeneratorWithVersion(config, rollbackVersion)
	if err := generator.KeepRegistrySecrets(client); err != nil {
		newVersionManager.UpdateVersionError(rollbackVersion.Version, err.Error())
		return err
	}

	if rollbackPrevious {
		generator.DoNotAsk()
	}
	generator.Restore(targetVersion.Live)
	if targetVersion.Live != nil {
		for name := range targetVersion.Live.PullSecrets {
			client.UsePullSecret(name)
		}
	}

	applied := false
	defer func() {
		if err := generator.FinishRollback(applied); err != nil {
			fmt.Printf("⚠️  Warning: failed to save the domains: %v\n", err)
		}
		if !applied && rollbackPrevious {
			fmt.Println("💡 --previous tries the same version again. To choose another one: shipyard releases, then shipyard rollback <version>")
		}
	}()

	fmt.Printf("📦 Generating rollback manifests...\n")

	if err := generator.GenerateAppManifests(); err != nil {
		// Mark rollback as failed
		newVersionManager.UpdateVersionError(rollbackVersion.Version, err.Error())
		return fmt.Errorf("failed to generate rollback manifests: %w", err)
	}

	// Update ingress if domains changed
	if err := generator.UpdateIngress(); err != nil {
		// Mark rollback as failed
		newVersionManager.UpdateVersionError(rollbackVersion.Version, err.Error())
		return fmt.Errorf("failed to update ingress: %w", err)
	}

	// Apply manifests to Kubernetes
	fmt.Println("☸️  Applying rollback to Kubernetes cluster...")
	secrets, err := generator.Secrets()
	if err != nil {
		newVersionManager.UpdateVersionError(rollbackVersion.Version, err.Error())
		return err
	}
	if err := client.ApplyManifests(config.App.Name, config.App.GetDNSName(), config.App.GetNamespace(), secrets); err != nil {
		// Mark rollback as failed
		newVersionManager.UpdateVersionError(rollbackVersion.Version, err.Error())
		return err
	}

	applied = true

	// Mark rollback as successful
	if err := newVersionManager.UpdateVersionStatus(rollbackVersion.Version, "success"); err != nil {
		fmt.Printf("⚠️  Warning: failed to update version status: %v\n", err)
	}

	saveLive(client, newVersionManager, config, rollbackVersion.Version)

	fmt.Printf("✅ Rollback successful!\n")
	fmt.Printf("   Rolled back from current to %s (%s)\n", targetVersion.Version, targetVersion.ImageTag)
	fmt.Printf("   New deployment version: %s\n", rollbackVersion.Version)
	fmt.Println("💡 paas.yaml did not change: correct it before the next deploy, which applies it again.")

	return nil
}

// runRollbackInteractive provides an interactive rollback menu
func runRollbackInteractive() error {
	fmt.Println("🔄 Interactive Rollback")
	fmt.Println("======================")

	// Parse current config to get app name
	config, err := loadConfig(rollbackFile)
	if err != nil {
		return fmt.Errorf("failed to load paas.yaml: %w", err)
	}

	fmt.Printf("App: %s\n", config.App.Name)

	// Load version manager
	versionManager := manifests.NewVersionManager(config.App.Name)

	// Get deployment history
	versionPointers, err := versionManager.ListSuccessfulVersions(10)
	if err != nil {
		return fmt.Errorf("failed to get deployment history: %w", err)
	}

	// Convert []*DeploymentVersion to []DeploymentVersion for easier handling
	versions := make([]manifests.DeploymentVersion, 0, len(versionPointers))
	for _, v := range versionPointers {
		if v != nil {
			versions = append(versions, *v)
		}
	}

	if len(versions) == 0 {
		return fmt.Errorf("no deployment of %s worked yet", config.App.Name)
	}

	// Display deployment options
	fmt.Println("\nAvailable deployments:")
	fmt.Printf("%-5s %-15s %-25s %-10s %-20s\n", "No.", "Version", "Image Tag", "Status", "Deployed")
	fmt.Println("─────────────────────────────────────────────────────────────────────────")

	successfulVersions := []manifests.DeploymentVersion{}
	for _, version := range versions {
		// Only show successful deployments for rollback
		if version.Status == "success" {
			successfulVersions = append(successfulVersions, version)

			statusIcon := "✅"
			switch version.Status {
			case "failed":
				statusIcon = "❌"
			case "pending":
				statusIcon = "⏳"
			}

			fmt.Printf("%-5d %-15s %-25s %-10s %-20s\n",
				len(successfulVersions),
				version.Version,
				version.ImageTag,
				statusIcon,
				version.Timestamp.Local().Format("2006-01-02 15:04"),
			)
		}
	}

	if len(successfulVersions) == 0 {
		fmt.Println("📋 No successful deployments found for rollback")
		return nil
	}

	fmt.Println("  0. Cancel")

	fmt.Print("\nSelect deployment to rollback to: ")
	var choice string
	if _, err := fmt.Scanln(&choice); errors.Is(err, io.EOF) {
		return fmt.Errorf("nobody can answer here: give a version, or use --previous")
	}

	if choice == "0" || strings.TrimSpace(choice) == "" {
		fmt.Println("❌ Rollback cancelled")
		return nil
	}

	index, err := strconv.Atoi(strings.TrimSpace(choice))
	if err != nil || index < 1 || index > len(successfulVersions) {
		return fmt.Errorf("invalid selection: must be between 1-%d", len(successfulVersions))
	}

	selectedVersion := successfulVersions[index-1]

	// Show rollback confirmation
	fmt.Printf("\n🎯 Rollback Details:\n")
	fmt.Printf("   From: %s (%s)\n", config.App.Image, "current")
	fmt.Printf("   To: %s (%s)\n", selectedVersion.Image, selectedVersion.Version)
	fmt.Printf("   Deployed: %s\n", selectedVersion.Timestamp.Local().Format("2006-01-02 15:04:05"))

	// Confirm rollback
	fmt.Print("\n⚠️  Are you sure you want to rollback? (y/N): ")
	var confirm string
	if _, err := fmt.Scanln(&confirm); errors.Is(err, io.EOF) {
		return fmt.Errorf("nobody can answer here: give a version, or use --previous")
	}

	if strings.ToLower(strings.TrimSpace(confirm)) != "y" {
		fmt.Println("❌ Rollback cancelled")
		return nil
	}

	// Perform rollback
	return runRollback(selectedVersion.Version)
}
