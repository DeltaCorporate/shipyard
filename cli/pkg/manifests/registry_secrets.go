package manifests

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shipyard/cli/pkg/k8s"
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

	if g.restored != nil {
		return g.restoreRegistrySecrets(manager)
	}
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
	for _, name := range g.deployedSecrets {
		if err := g.renewRegistrySecret(manager, name); err != nil {
			return err
		}
	}
	return nil
}

func (g *Generator) renewRegistrySecret(manager *registry.Manager, name string) error {
	account, ok := g.deployedAccounts[name]
	if !ok || account.Registry == "" {
		return nil // not from Shipyard
	}
	saved, err := manager.ListRegistries()
	if err != nil {
		return err
	}
	for _, candidate := range saved {
		if candidate.RegistryURL != account.Registry {
			continue
		}
		if candidate.Username != account.Username {
			fmt.Printf("ℹ️  Secret %s keeps the account %s of %s. This machine has %s: to use it, choose the registry when deploy asks\n",
				name, account.Username, account.Registry, candidate.Username)
			return nil
		}
		if candidate.CreatedAt.Before(account.SavedAt) {
			return nil // someone deployed a newer token from another machine
		}
		credentials, err := manager.GetRegistry(candidate.RegistryURL)
		if err != nil {
			fmt.Printf("⚠️  Secret %s stays as it is: %v\n", name, err)
			return nil
		}
		return g.addRegistrySecret(manager, name, credentials)
	}
	return nil
}

// restoreRegistrySecrets gives the app the registries of the version of a rollback.
func (g *Generator) restoreRegistrySecrets(manager *registry.Manager) ([]string, error) {
	names := []string{}
	for name := range g.restored.PullSecrets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		wanted, current := g.restored.PullSecrets[name], g.deployedAccounts[name]
		if wanted.Registry == "" {
			continue // the user created it
		}
		if wanted.Registry == current.Registry { // its account can be a new one
			if err := g.renewRegistrySecret(manager, name); err != nil {
				return nil, err
			}
			continue
		}
		credentials, err := manager.GetRegistry(wanted.Registry)
		if err != nil {
			return nil, fmt.Errorf("this version used %s, and this machine cannot open it. Run shipyard registry add %s first: %w",
				wanted.Registry, wanted.Registry, err)
		}
		if credentials.Username != wanted.Username {
			fmt.Printf("⚠️  This version used the account %s of %s. This machine has %s, which the app will use\n",
				wanted.Username, wanted.Registry, credentials.Username)
		}
		if err := g.addRegistrySecret(manager, name, credentials); err != nil {
			return nil, err
		}
	}
	return names, nil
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
	savedAt := credentials.CreatedAt
	if savedAt.IsZero() { // typed during this deploy
		savedAt = time.Now()
	}
	meta := g.meta(name)
	meta.Annotations = map[string]string{k8s.SavedAtAnnotation: savedAt.UTC().Format(time.RFC3339)}
	g.secrets = append(g.secrets, &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: meta,
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: data},
	})
	return nil
}
