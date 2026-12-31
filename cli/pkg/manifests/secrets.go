package manifests

import (
	"fmt"
	"os"
	"path/filepath"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// generateSecrets creates the secrets.yaml file
func (g *Generator) generateSecrets(appDir string) error {
	file := filepath.Join(appDir, "secrets.yaml")
	if len(g.config.Secrets) == 0 {
		fmt.Printf("ℹ️  No secrets defined for %s, skipping secrets.yaml\n", g.config.App.Name)
		// That of an earlier deploy would be applied again
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove %s: %w", file, err)
		}
		return nil
	}

	data := map[string][]byte{}
	for key, value := range g.config.Secrets {
		data[key] = []byte(value)
	}
	return writeManifest(file, &corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: g.meta(g.config.App.GetDNSName() + "-secrets"),
		Type:       corev1.SecretTypeOpaque,
		Data:       data,
	})
}
