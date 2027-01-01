package k8s

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKubeconfigWinsInsideACluster(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config")
	content := "apiVersion: v1\nkind: Config\nclusters: [{name: c, cluster: {server: \"https://chosen.test\"}}]\ncontexts: [{name: c, context: {cluster: c}}]\ncurrent-context: c\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", file)
	t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
	t.Setenv("KUBERNETES_SERVICE_PORT", "443")
	config, err := loadKubeConfig()
	if err != nil || config.Host != "https://chosen.test" {
		t.Errorf("got %v, %v", config, err)
	}
}
