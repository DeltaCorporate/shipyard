package manifests

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/shipyard/cli/pkg/registry"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GenerateRegistrySecrets generates Kubernetes secrets for container registries with interactive or auto selection
func (g *Generator) GenerateRegistrySecrets() ([]string, error) {
	// Get registry manager
	manager, err := registry.NewManager()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize registry manager: %w", err)
	}
	defer manager.Close()

	var selectedRegistries []*registry.Registry

	if g.quiet {
		err = registry.ErrNoAnswer
	} else {
		selectedRegistries, err = manager.SelectRegistriesInteractive(g.config.App.Image)
	}
	if errors.Is(err, registry.ErrNoAnswer) {
		if len(g.deployedSecrets) > 0 {
			fmt.Printf("🔐 Keeping registry secrets: %s\n", strings.Join(g.deployedSecrets, ", "))
			if err := g.renewRegistrySecrets(manager); err != nil {
				return nil, err
			}
		} else {
			fmt.Println("✅ No registry secrets will be used")
		}
		return g.deployedSecrets, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select registries interactively: %w", err)
	}

	if len(selectedRegistries) == 0 {
		// No registries selected, return empty list
		return []string{}, nil
	}

	var secretNames []string

	// Generate secrets for each selected registry
	for i, selectedRegistry := range selectedRegistries {
		secretName, err := g.generateSingleRegistrySecret(selectedRegistry, i)
		if err != nil {
			return nil, fmt.Errorf("failed to generate secret for registry %s: %w", selectedRegistry.RegistryURL, err)
		}
		secretNames = append(secretNames, secretName)
	}

	return secretNames, nil
}

// renewRegistrySecrets writes the kept secrets again with the credentials saved on this machine: a
// token can be new since the last deploy.
func (g *Generator) renewRegistrySecrets(manager *registry.Manager) error {
	saved, err := manager.ListRegistries()
	if err != nil {
		return err
	}
	for _, name := range g.deployedSecrets {
		for _, candidate := range saved {
			if g.deployedRegistries[name] != candidate.RegistryURL {
				continue
			}
			credentials, err := manager.GetRegistry(candidate.RegistryURL)
			if err != nil {
				fmt.Printf("⚠️  Secret %s stays as it is: %v\n", name, err)
				continue
			}
			if err := g.addRegistrySecret(manager, name, credentials); err != nil {
				return err
			}
		}
	}
	return nil
}

// generateSingleRegistrySecret generates a secret for a single registry
func (g *Generator) generateSingleRegistrySecret(selectedRegistry *registry.Registry, index int) (string, error) {
	// Get registry manager
	manager, err := registry.NewManager()
	if err != nil {
		return "", fmt.Errorf("failed to initialize registry manager: %w", err)
	}
	defer manager.Close()

	// Generate unique secret name
	var secretName string
	if index == 0 {
		secretName = fmt.Sprintf("%s-registry-secret", g.config.App.GetDNSName())
	} else {
		secretName = fmt.Sprintf("%s-registry-secret-%d", g.config.App.GetDNSName(), index+1)
	}

	return secretName, g.addRegistrySecret(manager, secretName, selectedRegistry)
}

func (g *Generator) addRegistrySecret(manager *registry.Manager, name string, credentials *registry.Registry) error {
	dockerConfig, err := manager.CreateDockerConfigSecret(credentials)
	if err != nil {
		return fmt.Errorf("failed to create docker config: %w", err)
	}
	data, err := json.Marshal(dockerConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal docker config: %w", err)
	}
	g.secrets = append(g.secrets, &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: g.meta(name),
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: data},
	})
	return nil
}
