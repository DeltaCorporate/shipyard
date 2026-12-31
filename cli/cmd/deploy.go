package cmd

import (
	"fmt"
	"log"
	"strings"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	versionpkg "github.com/shipyard/cli/pkg/version"
	"github.com/spf13/cobra"
)

var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploy an application to Kubernetes",
	Long: `Deploy your application by generating Kubernetes manifests and applying them to the cluster.
This will create:
- A deployment.yaml for your application
- Secrets go to the cluster only, never to a file
- A service.yaml for internal load balancing
- Update shared ingress files for domains

You'll be prompted to select which registry secrets to use.

With cicd.enabled, your pipeline owns the image: deploy applies the rest of paas.yaml
and keeps the image that is running. Use --image to choose one.`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := runDeploy(); err != nil {
			log.Fatalf("Deploy failed: %v", err)
		}
	},
}

var deployImage string

func init() {
	deployCmd.Flags().StringVar(&deployImage, "image", "", "Image to deploy, instead of the one in paas.yaml")
}

// selectImage decides which image to deploy. In CI/CD mode the pipeline updates the image
// in the cluster, so the one in paas.yaml is only used for the first deployment.
func selectImage(flag, configured, deployed string, cicd bool) (string, error) {
	image := configured
	if flag != "" {
		image = flag
	} else if cicd && deployed != "" && !strings.Contains(deployed, "${") {
		// Older versions could send a literal ${IMAGE_TAG} to the cluster: never keep it.
		image = deployed
	}
	if image == "" {
		return "", fmt.Errorf("no image to deploy: use --image, or set app.image in paas.yaml")
	}
	if strings.Contains(image, "${") {
		return "", fmt.Errorf("image %s contains a variable, and Shipyard does not replace variables: use --image to give the real one", image)
	}
	return image, nil
}

// saveDigest keeps the exact image of a deployment for later rollbacks.
func saveDigest(client *k8s.Client, versions *manifests.VersionManager, config *manifests.Config, version string) {
	digest, err := client.RunningDigest(config.App.GetDNSName(), config.App.GetNamespace(), config.App.Image)
	if err == nil && digest != "" {
		err = versions.SaveDigest(version, digest)
	}
	if err != nil {
		fmt.Printf("⚠️  Warning: a rollback to this version will use its tag, because its digest is not known: %v\n", err)
	}
}

func runDeploy() error {
	// Check for updates (non-blocking)
	go versionpkg.NotifyIfUpdateAvailable(versionpkg.Current)

	fmt.Println("🚀 Starting deployment...")

	// 1. Parse paas.yaml configuration
	config, err := loadValidConfig("paas.yaml")
	if err != nil {
		return err
	}

	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}

	deployed := ""
	if config.CICD.Enabled && deployImage == "" {
		deployed, err = client.GetDeployedImage(config.App.GetDNSName(), config.App.GetNamespace())
		if err != nil {
			return err
		}
	}
	image, err := selectImage(deployImage, config.App.Image, deployed, config.CICD.Enabled)
	if err != nil {
		return err
	}
	if image != config.App.Image {
		fmt.Printf("🐳 Using image %s instead of %s from paas.yaml\n", image, config.App.Image)
		if image == deployed {
			fmt.Println("   In CI/CD mode, the image running in the cluster stays. Use --image to choose another one.")
		}
		config.App.Image = image
	}
	if deployed != "" && image == deployed {
		client.ExpectImage(image)
	}

	// 2. Create version manager and generate new version
	versionManager := manifests.NewVersionManager(config.App.Name)
	deployVersion, err := versionManager.GenerateVersion(config)
	if err != nil {
		return fmt.Errorf("failed to generate version: %w", err)
	}

	// Save the deployment version
	if err := versionManager.SaveVersion(deployVersion); err != nil {
		return fmt.Errorf("failed to save version: %w", err)
	}

	// 3. Generate manifests for the application with version tracking
	generator := manifests.NewGeneratorWithVersion(config, deployVersion)
	if err := generator.KeepRegistrySecrets(client); err != nil {
		versionManager.UpdateVersionError(deployVersion.Version, err.Error())
		return err
	}

	fmt.Printf("📦 Generating manifests for app: %s (version: %s)\n", config.App.Name, deployVersion.Version)

	if err := generator.GenerateAppManifests(); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionError(deployVersion.Version, err.Error())
		return fmt.Errorf("failed to generate app manifests: %w", err)
	}

	// 4. Update the ingress of the app
	fmt.Println("🌐 Updating ingress configuration...")
	if err := generator.UpdateIngress(); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionError(deployVersion.Version, err.Error())
		return fmt.Errorf("failed to update ingress: %w", err)
	}

	// 5. Apply manifests to Kubernetes
	fmt.Println("☸️  Applying to Kubernetes cluster...")
	fmt.Printf("🔧 Applying manifests for %s...\n", config.App.Name)
	secrets, err := generator.Secrets()
	if err != nil {
		versionManager.UpdateVersionError(deployVersion.Version, err.Error())
		return err
	}
	if err := client.ApplyManifests(config.App.Name, config.App.GetDNSName(), config.App.GetNamespace(), secrets); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionError(deployVersion.Version, err.Error())

		return err
	}

	// Mark deployment as successful
	if err := versionManager.UpdateVersionStatus(deployVersion.Version, "success"); err != nil {
		fmt.Printf("⚠️  Warning: failed to update version status: %v\n", err)
	}

	saveDigest(client, versionManager, config, deployVersion.Version)

	fmt.Printf("✅ Deployment successful!\n")
	fmt.Printf("   App: %s\n", config.App.Name)
	fmt.Printf("   Version: %s\n", deployVersion.Version)
	fmt.Printf("   Image: %s\n", config.App.Image)

	// Offer to show logs
	fmt.Printf("\n💡 To follow logs, run: shipyard logs %s -f\n", config.App.Name)
	fmt.Printf("💡 To check status, run: shipyard status\n")

	return nil
}
