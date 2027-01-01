package manifests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/k8s"
)

// A preview shows the domains of the next deploy, and saves none.
func TestPreviewOfTheDomains(t *testing.T) {
	for title, tc := range map[string]struct {
		config  []string
		hosts   []string
		removed bool
		fails   bool
	}{
		"new domain":      {config: []string{"b.test", "a.test", "a.test"}, hosts: []string{"a.test", "b.test"}},
		"kept":            {hosts: []string{"saved.test"}},
		"all removed":     {config: []string{}, removed: true},
		"used by another": {config: []string{"taken.test"}, fails: true},
	} {
		t.Run(title, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			manager, err := domains.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			for host, app := range map[string]string{"saved.test": "blog", "taken.test": "shop"} {
				if err := manager.AddDomain(app, host); err != nil {
					t.Fatal(err)
				}
			}
			dir := t.TempDir()
			g := NewGenerator(&Config{App: AppConfig{Name: "blog", Image: "app:1", Port: 80}, Domains: tc.config})
			g.Preview(dir)
			if err := g.UpdateIngress(); (err != nil) != tc.fails {
				t.Fatal(err)
			}
			saved, err := manager.GetDomainsForApp("blog")
			if err != nil || len(saved) != 1 || saved[0].Hostname != "saved.test" {
				t.Errorf("the preview changed the saved domains: %v, %v", saved, err)
			}
			manifest, _ := os.ReadFile(filepath.Join(dir, "apps", "blog", "ingress.yaml"))
			if got := strings.Count(string(manifest), "- host:"); got != len(tc.hosts) {
				t.Errorf("got %d domains, want %q:\n%s", got, tc.hosts, manifest)
			}
			if _, err := os.Stat(filepath.Join(dir, "apps", "blog", k8s.RemovedIngressFile)); (err == nil) != tc.removed {
				t.Errorf("removed: %v", err)
			}
		})
	}
}
