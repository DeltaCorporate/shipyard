package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/manifests"
	versionpkg "github.com/shipyard/cli/pkg/version"
	"github.com/spf13/cobra"
	"golang.org/x/term"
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

The app gets the saved credentials of the registry that its image names. The only question is
whether to change the account of an app that already has one: in a pipeline, use --yes or --registry.

With cicd.enabled, your pipeline owns the image: deploy applies the rest of paas.yaml
and keeps the image that is running. Use --image to choose one.

Exits with code 2 when the configuration is not valid, 3 when the cluster does not answer, and 1
for any other error.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if err := runDeploy(); err != nil {
			fail("Deploy failed", err)
		}
	},
}

var (
	deployImage      string
	deployFile       string
	deployRegistries []string
	deployYes        bool
	deployDryRun     bool
)

func init() {
	deployCmd.Flags().StringVarP(&deployFile, "file", "f", "paas.yaml", "Configuration file")
	deployCmd.Flags().StringSliceVar(&deployRegistries, "registry", nil, "Saved registry to use, instead of the one of the image. \"none\" for no credentials")
	deployCmd.Flags().BoolVarP(&deployYes, "yes", "y", false, "Use the registry account of this machine, without asking")
	deployCmd.Flags().BoolVar(&deployDryRun, "dry-run", false, "Show what would change in the cluster, without deploying")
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
		return "", configError{fmt.Errorf("no image to deploy: use --image, or set app.image in paas.yaml")}
	}
	if strings.Contains(image, "${") {
		return "", configError{fmt.Errorf("image %s contains a variable, and Shipyard does not replace variables: use --image to give the real one", image)}
	}
	return image, nil
}

// saveLive keeps what the cluster runs for later rollbacks.
func saveLive(client *k8s.Client, versions *manifests.VersionManager, config *manifests.Config, version string) {
	name, namespace := config.App.GetDNSName(), config.App.GetNamespace()
	err := func() error {
		digest, err := client.RunningDigest(name, namespace, config.App.Image)
		if err != nil {
			return err
		}
		secrets, err := client.GetImagePullSecrets(name, namespace)
		if err != nil {
			return err
		}
		live := &manifests.LiveState{}
		if live.PullSecrets, err = client.RegistryAccounts(name, namespace, secrets); err != nil {
			return err
		}
		// Not those of this machine: someone can have added one from another
		if live.Domains, err = client.PublishedDomains(config.App.Name, name, namespace); err != nil {
			return err
		}
		return versions.SaveLive(version, digest, live)
	}()
	if err != nil {
		fmt.Printf("⚠️  Warning: a later rollback to this version may not find its exact image, domains and registries: %v\n", err)
	}
}

// chooseImage sets the image to deploy, from --image, paas.yaml or, in CI/CD mode, the cluster.
func chooseImage(client *k8s.Client, config *manifests.Config) error {
	deployed := ""
	var err error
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
		fmt.Printf("🐳 Using image %s instead of %s from %s\n", image, config.App.Image, deployFile)
		if image == deployed {
			fmt.Println("   In CI/CD mode, the image running in the cluster stays. Use --image to choose another one.")
		}
		config.App.Image = image
	}
	if deployed != "" && image == deployed {
		client.ExpectImage(image)
	}
	return nil
}

// useSavedAccount asks whether an app should change its registry account.
func useSavedAccount(question string) bool {
	if deployYes {
		return true
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Print(question + " [y/N]: ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// previewDeploy shows what a deploy would change.
func previewDeploy(client *k8s.Client, config *manifests.Config) error {
	dir, err := os.MkdirTemp("", "shipyard-preview")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	generator := manifests.NewGenerator(config)
	generator.Preview(dir)
	generator.UseRegistries(deployRegistries)
	generator.AskWith(useSavedAccount)
	if err := generator.KeepRegistrySecrets(client); err != nil {
		return err
	}
	if err := generator.GenerateAppManifests(); err != nil {
		return err
	}
	if err := generator.UpdateIngress(); err != nil {
		return err
	}
	secrets, err := generator.Secrets()
	if err != nil {
		return err
	}
	diff, err := client.Preview(dir, config.App.Name, config.App.GetDNSName(), config.App.GetNamespace(), secrets)
	if err != nil {
		return err
	}
	if diff == "" {
		fmt.Println("✅ Nothing would change")
		return nil
	}
	fmt.Printf("\n%s💡 Nothing was deployed. To apply these changes, run the same command without --dry-run\n", diff)
	return nil
}

func runDeploy() error {
	// Check for updates (non-blocking)
	go versionpkg.NotifyIfUpdateAvailable(versionpkg.Current)

	if deployDryRun {
		fmt.Println("🔍 Comparing with the cluster...")
	} else {
		fmt.Println("🚀 Starting deployment...")
	}

	// 1. Parse paas.yaml configuration
	config, err := loadValidConfig(deployFile)
	if err != nil {
		return err
	}

	client, err := k8s.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create k8s client: %w", err)
	}

	if deployDryRun {
		if err := chooseImage(client, config); err != nil {
			return err
		}
		return previewDeploy(client, config)
	}

	versionManager := manifests.NewVersionManager(config.App.Name)
	if err := chooseImage(client, config); err != nil {
		// "rollback --previous" must see that the version before this deploy still runs
		if failed, saveErr := versionManager.GenerateVersion(config); saveErr == nil && versionManager.SaveVersion(failed) == nil {
			versionManager.UpdateVersionError(failed.Version, err.Error())
		}
		return err
	}

	// 2. Generate a new version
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
	generator.UseRegistries(deployRegistries)
	generator.AskWith(useSavedAccount)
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

	saveLive(client, versionManager, config, deployVersion.Version)

	fmt.Printf("✅ Deployment successful!\n")
	fmt.Printf("   App: %s\n", config.App.Name)
	fmt.Printf("   Version: %s\n", deployVersion.Version)
	fmt.Printf("   Image: %s\n", config.App.Image)

	// Offer to show logs
	fmt.Printf("\n💡 To follow logs, run: shipyard logs %s -f\n", config.App.Name)
	fmt.Printf("💡 To check status, run: shipyard status\n")

	return nil
}
