package manifests

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/registry"
	corev1 "k8s.io/api/core/v1"
)

func TestPreviousVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		history []string // status, and "to N" for a rollback to the Nth
		want    int      // 0: an error
	}{
		{"the latest works", []string{"success", "success"}, 1},
		{"the latest failed", []string{"success", "success", "failed"}, 2},
		{"two failed", []string{"success", "failed", "failed"}, 1},
		{"the rollback failed", []string{"success", "success", "failed to 1"}, 1},
		{"the rollback was stopped", []string{"success", "success", "pending to 1"}, 1},
		{"the rollback worked", []string{"success", "success", "success to 1"}, 2},
		{"only one", []string{"success"}, 0},
		{"none works", []string{"failed", "failed"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			vm := NewVersionManager("blog")
			for i, entry := range tc.history {
				status, target, _ := strings.Cut(entry, " to ")
				version := &DeploymentVersion{Version: fmt.Sprintf("v%d", i+1), Image: "app:1", Config: &Config{},
					Status: status, Timestamp: time.Now().Add(time.Duration(i) * time.Minute)}
				if target != "" {
					version.RollbackTo = "v" + target
				}
				if err := vm.SaveVersion(version); err != nil {
					t.Fatal(err)
				}
			}
			got, err := vm.PreviousVersion()
			if tc.want == 0 {
				if err == nil {
					t.Errorf("got %s, want an error", got.Version)
				}
				return
			}
			if err != nil || got.Version != fmt.Sprintf("v%d", tc.want) {
				t.Errorf("got %v, %v, want v%d", got, err, tc.want)
			}
		})
	}
}

func TestLiveStateComesBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	vm := NewVersionManager("blog")
	if err := vm.SaveVersion(&DeploymentVersion{Version: "v1", Image: "app:1", Config: &Config{}, Status: "success", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	version, err := vm.GetVersionByIdentifier("v1")
	if err != nil || version.Live != nil {
		t.Fatalf("an old version: %v, %v", version, err)
	}
	live := &LiveState{Domains: []string{"a.test"}, PullSecrets: map[string]k8s.RegistryAccount{
		"blog-registry-secret": {Registry: "ghcr.io", Username: "me", SavedAt: time.Now().UTC().Truncate(time.Second)}}}
	if err := vm.SaveLive("v1", "sha256:abc", live); err != nil {
		t.Fatal(err)
	}
	version, err = vm.GetVersionByIdentifier("v1")
	if err != nil || version.ImageHash != "sha256:abc" || !reflect.DeepEqual(version.Live, live) {
		t.Errorf("got %+v, %v", version, err)
	}
}

func TestRestoreDomains(t *testing.T) {
	for name, tc := range map[string]struct {
		live *LiveState
		want []string
	}{
		"known":     {&LiveState{Domains: []string{"old.test"}}, []string{"old.test"}},
		"none":      {&LiveState{Domains: []string{}}, nil},
		"shared":    {&LiveState{}, []string{"now.test", "old.test"}},
		"not known": {nil, []string{"now.test", "old.test"}},
		"taken":     {&LiveState{Domains: []string{"old.test", "shop.test"}}, []string{"old.test"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			manager, err := domains.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			for _, host := range []string{"old.test", "now.test"} {
				if err := manager.AddDomain("blog", host); err != nil {
					t.Fatal(err)
				}
			}
			if err := manager.AddDomain("shop", "shop.test"); err != nil {
				t.Fatal(err)
			}
			g := NewGenerator(&Config{App: AppConfig{Name: "blog", Image: "app:1", Port: 80}})
			g.Restore(tc.live)
			removed := filepath.Join(g.outputDir, "apps", "blog", k8s.RemovedIngressFile)

			// A rollback that fails changes nothing for the next deploy
			if err := g.UpdateIngress(); err != nil {
				t.Fatal(err)
			}
			if err := g.FinishRollback(false); err != nil {
				t.Fatal(err)
			}
			if saved, err := manager.GetDomainsForApp("blog"); err != nil || len(saved) != 2 {
				t.Errorf("after a failure: %v, %v", saved, err)
			}
			if _, err := os.Stat(removed); !os.IsNotExist(err) {
				t.Errorf("after a failure, the next deploy removes the ingress: %v", err)
			}

			if err := g.UpdateIngress(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(removed); (err == nil) != (len(tc.want) == 0) {
				t.Errorf("mark to remove the ingress: %v", err)
			}
			if err := g.FinishRollback(true); err != nil {
				t.Fatal(err)
			}
			current, err := manager.GetDomainsForApp("blog")
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, domain := range current {
				got[domain.Hostname] = true
			}
			want := map[string]bool{}
			for _, host := range tc.want {
				want[host] = true
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// The domains of now can come from another machine: this one would not see that they go.
func TestDeployAfterAnInterruptedRollback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config := &Config{App: AppConfig{Name: "blog", Image: "app:1", Port: 80}}
	rollback := NewGenerator(config)
	rollback.Restore(&LiveState{Domains: []string{}})
	if err := rollback.UpdateIngress(); err != nil {
		t.Fatal(err)
	}
	removed := filepath.Join(rollback.outputDir, "apps", "blog", k8s.RemovedIngressFile)
	if _, err := os.Stat(removed); err != nil {
		t.Fatal(err)
	}
	if err := NewGenerator(config).UpdateIngress(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(removed); !os.IsNotExist(err) {
		t.Errorf("the deploy removes the ingress: %v", err)
	}
}

func TestRegistrySecretsWithoutQuestions(t *testing.T) {
	const name = "blog-registry-secret"
	now := time.Now()
	account := func(registry, user string, saved time.Time) map[string]k8s.RegistryAccount {
		return map[string]k8s.RegistryAccount{name: {Registry: registry, Username: user, SavedAt: saved}}
	}
	for _, tc := range []struct {
		title    string
		deployed map[string]k8s.RegistryAccount
		restored *LiveState
		want     string // the registry of the secret that is written
		names    int
		fails    bool
	}{
		{"same account", account("ghcr.io", "me", now.Add(-time.Hour)), nil, "ghcr.io", 1, false},
		{"secret of an older version", account("ghcr.io", "me", time.Time{}), nil, "ghcr.io", 1, false},
		{"newer token in the cluster", account("ghcr.io", "me", now.Add(time.Hour)), nil, "", 1, false},
		{"another account", account("ghcr.io", "ci", time.Time{}), nil, "", 1, false},
		{"not from Shipyard", account("", "", time.Time{}), nil, "", 1, false},
		{"rollback to a private image", nil, &LiveState{PullSecrets: account("ghcr.io", "me", now)}, "ghcr.io", 1, false},
		{"rollback to another registry", account("docker.io", "me", now), &LiveState{PullSecrets: account("ghcr.io", "me", now)}, "ghcr.io", 1, false},
		{"rollback to a former account", account("ghcr.io", "me", now.Add(-time.Hour)), &LiveState{PullSecrets: account("ghcr.io", "former", now)}, "ghcr.io", 1, false},
		{"rollback to a public image", account("ghcr.io", "me", now), &LiveState{}, "", 0, false},
		{"rollback without the credentials", nil, &LiveState{PullSecrets: account("quay.io", "me", now)}, "", 0, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			manager, err := registry.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			if err := manager.AddRegistry("ghcr.io", "me", "token", true); err != nil {
				t.Fatal(err)
			}
			// Only a new token has a new date
			if err := manager.AddRegistry("docker.io", "me", "token", true); err != nil {
				t.Fatal(err)
			}
			g := NewGenerator(&Config{App: AppConfig{Name: "blog", Image: "ghcr.io/me/app:1", Port: 80}})
			g.DoNotAsk()
			g.deployedAccounts = tc.deployed
			for secret := range tc.deployed {
				g.deployedSecrets = append(g.deployedSecrets, secret)
			}
			if tc.restored != nil {
				g.Restore(tc.restored)
			}
			names, err := g.GenerateRegistrySecrets()
			if (err != nil) != tc.fails || len(names) != tc.names {
				t.Fatalf("got %v, %v", names, err)
			}
			written := ""
			for _, object := range g.secrets {
				written += string(object.(*corev1.Secret).Data[corev1.DockerConfigJsonKey])
			}
			if (tc.want == "") != (written == "") || !strings.Contains(written, tc.want) {
				t.Errorf("wrote %q, want %q", written, tc.want)
			}
		})
	}
}
