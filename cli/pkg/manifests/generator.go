package manifests

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/shipyard/cli/pkg/config"
	"github.com/shipyard/cli/pkg/k8s"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Generator handles the generation of Kubernetes manifests
type Generator struct {
	config           *Config
	outputDir        string
	version          *DeploymentVersion // Add version tracking
	imagePullSecrets []string           // Registry secrets for private images
	deployedSecrets  []string           // Those of the running version
	quiet            bool               // Keep them without asking
	registries       []string           // Those that the user chose
	confirm          func(question string) bool
	preview          bool // Write to outputDir only: no domain is saved
	deployedAccounts map[string]k8s.RegistryAccount
	publicImage      string   // it runs without any registry secret
	namespaceSecrets []string // those of the pods that name none
	rollback         bool
	restored         *LiveState       // of the version of the rollback, nil when it is not known
	restoredHosts    []string         // the domains that the rollback publishes, nil when they do not change
	secrets          []runtime.Object // For the cluster only: they never touch the disk
}

// NewGenerator creates a new manifest generator
func NewGenerator(cfg *Config) *Generator {
	// Get manifests directory from global config
	manifestsDir, err := config.GetManifestsDir()
	if err != nil {
		// Fallback to local directory on error
		manifestsDir = "manifests"
	}

	return &Generator{
		config:           cfg,
		outputDir:        manifestsDir,
		version:          nil,
		imagePullSecrets: []string{},
	}
}

// NewGeneratorWithVersion creates a new manifest generator with version tracking
func NewGeneratorWithVersion(cfg *Config, version *DeploymentVersion) *Generator {
	// Get manifests directory from global config
	manifestsDir, err := config.GetManifestsDir()
	if err != nil {
		// Fallback to local directory on error
		manifestsDir = "manifests"
	}

	return &Generator{
		config:           cfg,
		outputDir:        manifestsDir,
		version:          version,
		imagePullSecrets: []string{},
	}
}

// Restore prepares a rollback to a version that had this state. nil means that it is not known:
// the app then keeps its registry secrets, and its domains if the paas.yaml of the version had none.
func (g *Generator) Restore(live *LiveState) {
	g.rollback, g.restored = true, live
}

// DoNotAsk keeps the registry secrets of the running version without any question.
func (g *Generator) DoNotAsk() { g.quiet = true }

// Preview writes the manifests to another directory, and saves nothing.
func (g *Generator) Preview(dir string) { g.preview, g.outputDir = true, dir }

// KeepRegistrySecrets reads the registry secrets of the running version.
func (g *Generator) KeepRegistrySecrets(client *k8s.Client) error {
	name, namespace := g.config.App.GetDNSName(), g.config.App.GetNamespace()
	secrets, err := client.GetImagePullSecrets(name, namespace)
	if err != nil {
		return err
	}
	g.deployedSecrets = secrets
	if g.deployedAccounts, err = client.RegistryAccounts(name, namespace, secrets); err != nil || len(secrets) > 0 {
		return err
	}
	if g.publicImage, err = client.PulledWithoutSecret(name, namespace); err != nil {
		return err
	}
	g.namespaceSecrets, err = client.NamespacePullSecrets(namespace)
	return err
}

// GenerateAppManifests creates all manifests for an application
func (g *Generator) GenerateAppManifests() error {
	// Generate namespace if specified
	if err := g.generateNamespace(); err != nil {
		return err
	}

	appDir := filepath.Join(g.outputDir, "apps", g.config.App.Name)

	// Create app directory
	if err := os.MkdirAll(appDir, 0700); err != nil {
		return fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}

	// Generate registry secrets if needed
	g.secrets = nil
	imagePullSecrets, err := g.GenerateRegistrySecrets()
	if err != nil {
		return fmt.Errorf("failed to generate registry secrets: %w", err)
	}
	g.imagePullSecrets = imagePullSecrets

	// Generate deployment.yaml
	if err := g.generateDeployment(appDir); err != nil {
		return fmt.Errorf("failed to generate deployment: %w", err)
	}

	if len(g.config.Secrets) > 0 {
		g.secrets = append(g.secrets, g.appSecret())
	}

	// Generate service.yaml
	if err := g.generateService(appDir); err != nil {
		return fmt.Errorf("failed to generate service: %w", err)
	}

	return nil
}

// Secrets returns the manifests of the secrets, for ApplyManifests.
func (g *Generator) Secrets() ([]byte, error) {
	return encodeManifest(g.secrets...)
}

// NamespaceFile is the name of the shared manifest of a namespace
func NamespaceFile(namespace string) string {
	return fmt.Sprintf("namespace-%s.yaml", namespace)
}

// generateNamespace creates a namespace manifest if needed
func (g *Generator) generateNamespace() error {
	targetNamespace := g.config.App.GetNamespace()

	// Skip if using default namespace
	if targetNamespace == "default" {
		return nil
	}

	sharedDir := filepath.Join(g.outputDir, "shared")
	if err := os.MkdirAll(sharedDir, 0700); err != nil {
		return fmt.Errorf("failed to create shared directory %s: %w", sharedDir, err)
	}

	namespacePath := filepath.Join(sharedDir, NamespaceFile(targetNamespace))

	// Check if namespace file already exists
	if _, err := os.Stat(namespacePath); err == nil {
		return nil // Already exists
	}

	return writeManifest(namespacePath, &corev1.Namespace{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
		ObjectMeta: metav1.ObjectMeta{
			Name:   targetNamespace,
			Labels: map[string]string{"managed-by": "shipyard", "app": g.config.App.Name},
		},
	})
}
