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

// generateSingleRegistrySecret generates a secret for a single registry
func (g *Generator) generateSingleRegistrySecret(selectedRegistry *registry.Registry, index int) (string, error) {
	// Get registry manager
	manager, err := registry.NewManager()
	if err != nil {
		return "", fmt.Errorf("failed to initialize registry manager: %w", err)
	}
	defer manager.Close()

	// Create Docker config secret
	dockerConfig, err := manager.CreateDockerConfigSecret(selectedRegistry)
	if err != nil {
		return "", fmt.Errorf("failed to create docker config: %w", err)
	}

	// Convert to JSON
	dockerConfigBytes, err := json.Marshal(dockerConfig)
	if err != nil {
		return "", fmt.Errorf("failed to marshal docker config: %w", err)
	}

	// Generate unique secret name
	var secretName string
	if index == 0 {
		secretName = fmt.Sprintf("%s-registry-secret", g.config.App.GetDNSName())
	} else {
		secretName = fmt.Sprintf("%s-registry-secret-%d", g.config.App.GetDNSName(), index+1)
	}

	g.secrets = append(g.secrets, &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: g.meta(secretName),
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: dockerConfigBytes},
	})
	return secretName, nil
}
