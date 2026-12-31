package cmd

import (
	"bufio"
	"fmt"
	"log"
	"os"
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
- A secrets.yaml for environment variables (base64 encoded)  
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
	if strings.Contains(image, "${") {
		return "", fmt.Errorf("image %s contains a variable, and Shipyard does not replace variables: use --image to give the real one", image)
	}
	return image, nil
}

func runDeploy() error {
	// Check for updates (non-blocking)
	go versionpkg.NotifyIfUpdateAvailable(versionpkg.Current)

	fmt.Println("🚀 Starting deployment...")

	// 1. Parse paas.yaml configuration
	config, err := manifests.LoadConfig("paas.yaml")
	if err != nil {
		return fmt.Errorf("failed to load paas.yaml: %w", err)
	}

	// 1.5. Validate DNS names and ask for confirmation if needed
	if err := validateAndConfirmDNSNames(config); err != nil {
		return fmt.Errorf("DNS validation failed: %w", err)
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
		return err
	}

	fmt.Printf("📦 Generating manifests for app: %s (version: %s)\n", config.App.Name, deployVersion.Version)

	if err := generator.GenerateAppManifests(); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionStatus(deployVersion.Version, "failed")
		return fmt.Errorf("failed to generate app manifests: %w", err)
	}

	// 4. Update shared ingress files
	fmt.Println("🌐 Updating ingress configuration...")
	if err := generator.UpdateIngressManifests(); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionStatus(deployVersion.Version, "failed")
		return fmt.Errorf("failed to update ingress: %w", err)
	}

	// 5. Apply manifests to Kubernetes
	fmt.Println("☸️  Applying to Kubernetes cluster...")
	fmt.Printf("🔧 Applying manifests for %s...\n", config.App.Name)
	if err := client.ApplyManifests(config.App.Name, config.App.GetDNSName(), config.App.GetNamespace()); err != nil {
		// Mark deployment as failed
		versionManager.UpdateVersionStatus(deployVersion.Version, "failed")

		// Try to get some diagnostic information
		fmt.Println("\n🔍 Diagnostic information:")
		if pods, podErr := client.InNamespace(config.App.GetNamespace()).GetPods(config.App.GetDNSName()); podErr == nil {
			for _, pod := range pods {
				fmt.Printf("   Pod %s: %s\n", pod.Name, pod.Status.Phase)
				if pod.Status.Phase == "Failed" || pod.Status.Phase == "Pending" {
					for _, condition := range pod.Status.Conditions {
						if condition.Status == "False" {
							fmt.Printf("     - %s: %s\n", condition.Type, condition.Message)
						}
					}
				}
			}
		}

		return fmt.Errorf("failed to apply manifests: %w", err)
	}

	// Mark deployment as successful
	if err := versionManager.UpdateVersionStatus(deployVersion.Version, "success"); err != nil {
		fmt.Printf("⚠️  Warning: failed to update version status: %v\n", err)
	}

	fmt.Printf("✅ Deployment successful!\n")
	fmt.Printf("   App: %s\n", config.App.Name)
	fmt.Printf("   Version: %s\n", deployVersion.Version)
	fmt.Printf("   Image: %s\n", config.App.Image)

	// Offer to show logs
	fmt.Printf("\n💡 To follow logs, run: shipyard logs %s -f\n", config.App.Name)
	fmt.Printf("💡 To check status, run: shipyard status\n")

	return nil
}

// validateAndConfirmDNSNames checks if names need DNS normalization and asks for user confirmation
func validateAndConfirmDNSNames(config *manifests.Config) error {
	// Check if app name is DNS compliant
	originalName := config.App.Name
	// TODO: Add DNS validation instead of normalization
	_ = originalName // prevent unused variable warning

	changes := []string{}
	// DNS validation would go here

	// Check namespace if specified
	if config.App.Namespace != "" {
		originalNamespace := config.App.Namespace
		// TODO: Add DNS validation for namespace
		_ = originalNamespace // prevent unused variable warning
	}

	// If no changes needed, continue
	if len(changes) == 0 {
		return nil
	}

	// Show proposed changes and ask for confirmation
	fmt.Println("⚠️  Les noms suivants ne sont pas compatibles DNS-1035 et seront modifiés:")
	for _, change := range changes {
		fmt.Printf("   %s\n", change)
	}
	fmt.Println("\n📋 Règles DNS-1035:")
	fmt.Println("   - Uniquement lettres minuscules, chiffres et tirets (-)")
	fmt.Println("   - Doit commencer par une lettre")
	fmt.Println("   - Doit finir par une lettre ou un chiffre")

	fmt.Print("\n❓ Continuer avec ces modifications ? (y/N): ")
	reader := bufio.NewReader(os.Stdin)
	response, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("failed to read input: %w", err)
	}

	response = strings.ToLower(strings.TrimSpace(response))
	if response != "y" && response != "yes" && response != "oui" {
		fmt.Println("❌ Déploiement annulé")
		fmt.Println("💡 Modifiez votre paas.yaml pour utiliser des noms compatibles DNS")
		return fmt.Errorf("user cancelled deployment due to DNS name changes")
	}

	fmt.Println("✅ Modifications acceptées, déploiement en cours...")
	return nil
}
