package manifests

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/registry"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// NoRegistry, for UseRegistries, deploys without any registry secret.
const NoRegistry = "none"

// UseRegistries chooses the registries of the app, instead of the one that its image names.
func (g *Generator) UseRegistries(registries []string) { g.registries = registries }

// AskWith sets how to ask whether the app should change its account. Without it, the app keeps it.
func (g *Generator) AskWith(confirm func(question string) bool) { g.confirm = confirm }

// GenerateRegistrySecrets writes the secrets that open the image of the app, and returns their names.
func (g *Generator) GenerateRegistrySecrets() ([]string, error) {
	manager, err := registry.NewManager()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize registry manager: %w", err)
	}
	defer manager.Close()

	switch {
	case g.restored != nil:
		return g.restoreRegistrySecrets(manager)
	case g.quiet:
		return g.keepRegistrySecrets(manager)
	case len(g.registries) > 0:
		return g.chosenRegistrySecrets(manager)
	}
	return g.imageRegistrySecrets(manager)
}

func (g *Generator) keepRegistrySecrets(manager *registry.Manager) ([]string, error) {
	if len(g.deployedSecrets) > 0 {
		fmt.Printf("🔐 Keeping registry secrets: %s\n", strings.Join(g.deployedSecrets, ", "))
	}
	return g.deployedSecrets, g.renewRegistrySecrets(manager)
}

func (g *Generator) chosenRegistrySecrets(manager *registry.Manager) ([]string, error) {
	names := []string{}
	for i, url := range g.registries {
		if url == NoRegistry {
			if len(g.registries) > 1 {
				return nil, fmt.Errorf("--registry %s goes alone", NoRegistry)
			}
			fmt.Println("🔐 No registry secret")
			return names, nil
		}
		credentials, err := manager.GetRegistry(url)
		if err != nil {
			return nil, err
		}
		name := g.registrySecretName(i)
		names = append(names, name)
		if err := g.useRegistry(manager, name, credentials); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// imageRegistrySecrets looks for the credentials of the registry of the image. Secrets that the user
// created stay, and so does an account that already opens the image: changing it takes an answer.
func (g *Generator) imageRegistrySecrets(manager *registry.Manager) ([]string, error) {
	image := g.config.App.Image
	saved, err := manager.ForImage(image)
	if g.publicImage != "" && registry.Repository(g.publicImage) == registry.Repository(image) {
		// Credentials could only break it, for example with a token that expired
		if saved != nil {
			fmt.Printf("🔐 The app already pulls its image without credentials. To use those of %s: shipyard deploy --registry %s\n",
				saved.RegistryURL, saved.RegistryURL)
		}
		return []string{}, nil
	}
	others := g.namespaceSecrets
	var current []string
	for _, name := range g.deployedSecrets {
		account := g.deployedAccounts[name]
		if account.Registry == "" {
			others = append(others, name)
		} else if registry.Opens(account.Registry, image) {
			current = append(current, name)
		}
	}
	if err != nil {
		if len(current)+len(others) == 0 {
			return nil, err // the image is probably private
		}
		fmt.Printf("⚠️  %v\n", err)
		return g.keepRegistrySecrets(manager)
	}
	if saved == nil {
		if len(g.deployedSecrets) == 0 && registry.Host(image) != "docker.io" {
			fmt.Printf("ℹ️  No credentials for %s on this machine: fine if the image is public, otherwise run shipyard registry add %s\n",
				registry.Host(image), registry.Host(image))
		}
		return g.keepRegistrySecrets(manager)
	}

	if len(current) > 0 {
		for _, name := range current {
			if account := g.deployedAccounts[name]; registry.Same(account.Registry, saved.RegistryURL) && account.Username == saved.Username {
				return g.keepRegistrySecrets(manager)
			}
		}
		account := g.deployedAccounts[current[0]]
		question := fmt.Sprintf("🔐 The app uses the account %s of %s. This machine has %s of %s. Use it instead?",
			account.Username, account.Registry, saved.Username, saved.RegistryURL)
		if g.confirm == nil || !g.confirm(question) {
			if !registry.Same(account.Registry, saved.RegistryURL) { // otherwise, the renewal says it
				fmt.Printf("ℹ️  The app keeps the account %s of %s. To use %s: shipyard deploy --registry %s\n",
					account.Username, account.Registry, saved.Username, saved.RegistryURL)
			}
			return g.keepRegistrySecrets(manager)
		}
	}

	own := g.registrySecretName(0)
	names := []string{own}
	for _, name := range others {
		if name != own { // its secret is gone, or cannot be read
			names = append(names, name)
		}
	}
	return names, g.useRegistry(manager, own, saved)
}

func (g *Generator) registrySecretName(index int) string {
	name := g.config.App.GetDNSName() + "-registry-secret"
	if index > 0 {
		name += fmt.Sprintf("-%d", index+1)
	}
	return name
}

func (g *Generator) useRegistry(manager *registry.Manager, name string, credentials *registry.Registry) error {
	fmt.Printf("🔐 Registry: %s, account %s\n", credentials.RegistryURL, credentials.Username)
	return g.addRegistrySecret(manager, name, credentials)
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
		if !registry.Same(candidate.RegistryURL, account.Registry) {
			continue
		}
		if candidate.Username != account.Username {
			fmt.Printf("ℹ️  Secret %s keeps the account %s of %s. This machine has %s: to use it: shipyard deploy --registry %s\n",
				name, account.Username, account.Registry, candidate.Username, candidate.RegistryURL)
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

func (g *Generator) addRegistrySecret(manager *registry.Manager, name string, credentials *registry.Registry) error {
	dockerConfig, err := manager.CreateDockerConfigSecret(credentials)
	if err != nil {
		return fmt.Errorf("failed to create docker config: %w", err)
	}
	data, err := json.Marshal(dockerConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal docker config: %w", err)
	}
	meta := g.meta(name)
	meta.Annotations = map[string]string{k8s.SavedAtAnnotation: credentials.CreatedAt.UTC().Format(time.RFC3339)}
	g.secrets = append(g.secrets, &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: meta,
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: data},
	})
	return nil
}
