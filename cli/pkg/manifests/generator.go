package manifests

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/shipyard/cli/pkg/config"
	"github.com/shipyard/cli/pkg/k8s"
)

// Generator handles the generation of Kubernetes manifests
type Generator struct {
	config           *Config
	outputDir        string
	version          *DeploymentVersion // Add version tracking
	imagePullSecrets []string           // Registry secrets for private images
	deployedSecrets  []string           // Those of the running version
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

// KeepRegistrySecrets reads the registry secrets of the running version. They stay when nobody
// answers the question about registries, for example in a pipeline.
func (g *Generator) KeepRegistrySecrets(client *k8s.Client) error {
	secrets, err := client.GetImagePullSecrets(g.config.App.GetDNSName(), g.config.App.GetNamespace())
	g.deployedSecrets = secrets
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
	if err := os.MkdirAll(appDir, 0755); err != nil {
		return fmt.Errorf("failed to create app directory %s: %w", appDir, err)
	}

	// Generate registry secrets if needed
	imagePullSecrets, err := g.GenerateRegistrySecrets(appDir)
	if err != nil {
		return fmt.Errorf("failed to generate registry secrets: %w", err)
	}
	g.imagePullSecrets = imagePullSecrets

	// Generate deployment.yaml
	if err := g.generateDeployment(appDir); err != nil {
		return fmt.Errorf("failed to generate deployment: %w", err)
	}

	// Generate secrets.yaml (with base64 encoded values)
	if err := g.generateSecrets(appDir); err != nil {
		return fmt.Errorf("failed to generate secrets: %w", err)
	}

	// Generate service.yaml
	if err := g.generateService(appDir); err != nil {
		return fmt.Errorf("failed to generate service: %w", err)
	}

	return nil
}

// UpdateIngressManifests updates shared ingress files by domain (now uses database)
func (g *Generator) UpdateIngressManifests() error {
	// Use new database-based ingress generation
	return g.UpdateIngressFromDatabase(g.config.App.Name)
}

// CreateK8sClient creates a new Kubernetes client
func CreateK8sClient() (*k8s.Client, error) {
	return k8s.NewClient()
}

// DeleteManifestsFromDirectory deletes all Kubernetes resources from manifest files in a directory
func DeleteManifestsFromDirectory(client *k8s.Client, directory string) error {
	if client == nil {
		return fmt.Errorf("client is nil")
	}

	// Extract app name from directory path
	appName := filepath.Base(directory)

	// Use the client's delete method
	return client.DeleteManifests(appName)
}

// generateNamespace creates a namespace manifest if needed
func (g *Generator) generateNamespace() error {
	targetNamespace := g.config.App.GetNamespace()

	// Skip if using default namespace
	if targetNamespace == "default" {
		return nil
	}

	sharedDir := filepath.Join(g.outputDir, "shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		return fmt.Errorf("failed to create shared directory %s: %w", sharedDir, err)
	}

	namespacePath := filepath.Join(sharedDir, fmt.Sprintf("namespace-%s.yaml", targetNamespace))

	// Check if namespace file already exists
	if _, err := os.Stat(namespacePath); err == nil {
		return nil // Already exists
	}

	namespaceContent := fmt.Sprintf(`apiVersion: v1
kind: Namespace
metadata:
  name: %s
  labels:
    managed-by: shipyard
    app: %s
`, targetNamespace, g.config.App.Name)

	err := os.WriteFile(namespacePath, []byte(namespaceContent), 0644)
	if err != nil {
		return fmt.Errorf("failed to create namespace file: %w", err)
	}

	return nil
}
