package manifests

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shipyard/cli/pkg/k8s"
	"github.com/shipyard/cli/pkg/registry"
	corev1 "k8s.io/api/core/v1"
)

func TestRegistryOfTheImage(t *testing.T) {
	const own = "blog-registry-secret"
	type accounts = map[string]k8s.RegistryAccount
	former := accounts{own: {Registry: "ghcr.io", Username: "former"}}
	for title, tc := range map[string]struct {
		image    string
		deployed accounts
		public   string   // image that already runs without credentials
		shared   []string // secrets of the namespace
		choice   []string
		yes      bool
		names    []string
		opens    string // the registry of the secret that is written
		fails    bool
	}{
		"first deploy":                         {image: "ghcr.io/me/app", names: []string{own}, opens: "ghcr.io"},
		"registry without account":             {image: "quay.io/me/app"},
		"same account":                         {image: "ghcr.io/me/app", deployed: accounts{own: {Registry: "ghcr.io", Username: "me"}}, names: []string{own}, opens: "ghcr.io"},
		"another account":                      {image: "ghcr.io/me/app", deployed: former, names: []string{own}},
		"another account, accepted":            {image: "ghcr.io/me/app", deployed: former, yes: true, names: []string{own}, opens: "ghcr.io"},
		"the image moved":                      {image: "team/app", deployed: former, names: []string{own}, opens: "docker.io"},
		"moved without account":                {image: "quay.io/me/app", deployed: former, names: []string{own}},
		"secret of the user":                   {image: "ghcr.io/me/app", deployed: accounts{"mine": {}}, names: []string{own, "mine"}, opens: "ghcr.io"},
		"the secret is gone":                   {image: "ghcr.io/me/app", deployed: accounts{own: {}}, names: []string{own}, opens: "ghcr.io"},
		"already public":                       {image: "ghcr.io/me/app:2", public: "ghcr.io/me/app:1", shared: []string{"team"}, names: []string{}},
		"public, then chosen":                  {image: "ghcr.io/me/app:2", public: "ghcr.io/me/app:1", choice: []string{"ghcr.io"}, names: []string{own}, opens: "ghcr.io"},
		"public, other repository":             {image: "ghcr.io/me/app", public: "ghcr.io/me/site", names: []string{own}, opens: "ghcr.io"},
		"secrets of the namespace":             {image: "ghcr.io/me/app", shared: []string{"team"}, names: []string{own, "team"}, opens: "ghcr.io"},
		"Docker Hub, older address":            {image: "team/app", deployed: accounts{own: {Registry: "index.docker.io/v1", Username: "me"}}, names: []string{own}, opens: "docker.io"},
		"new token, other account of the team": {image: "ghcr.io/team/app", deployed: accounts{own: {Registry: "ghcr.io", Username: "me"}}, names: []string{own}, opens: "ghcr.io"},
		"chosen":                               {image: "quay.io/me/app", deployed: former, choice: []string{"docker.io", "ghcr.io"}, names: []string{own, own + "-2"}, opens: "docker.io ghcr.io"},
		"none":                                 {image: "ghcr.io/me/app", deployed: former, choice: []string{"none"}, names: []string{}},
		"none and another":                     {image: "ghcr.io/me/app", choice: []string{"ghcr.io", "none"}, fails: true},
		"unknown choice":                       {image: "ghcr.io/me/app", choice: []string{"quay.io"}, fails: true},
	} {
		t.Run(title, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			manager, err := registry.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			for url, user := range map[string]string{"ghcr.io": "me", "docker.io": "me", "ghcr.io/team": "other"} {
				if err := manager.AddRegistry(url, user, "token", false); err != nil {
					t.Fatal(err)
				}
			}
			g := NewGenerator(&Config{App: AppConfig{Name: "blog", Image: tc.image, Port: 80}})
			g.deployedAccounts = tc.deployed
			for name := range tc.deployed {
				g.deployedSecrets = append(g.deployedSecrets, name)
			}
			g.publicImage, g.namespaceSecrets = tc.public, tc.shared
			g.UseRegistries(tc.choice)
			g.AskWith(func(string) bool { return tc.yes })
			names, err := g.GenerateRegistrySecrets()
			if (err != nil) != tc.fails {
				t.Fatalf("got %v, %v", names, err)
			}
			if tc.fails {
				return
			}
			if !reflect.DeepEqual(names, tc.names) {
				t.Errorf("got %q, want %q", names, tc.names)
			}
			opens := strings.Fields(tc.opens)
			if len(g.secrets) != len(opens) {
				t.Fatalf("wrote %d secrets, want %d", len(g.secrets), len(opens))
			}
			for i, object := range g.secrets {
				if data := string(object.(*corev1.Secret).Data[corev1.DockerConfigJsonKey]); !strings.Contains(data, `"`+opens[i]+`"`) {
					t.Errorf("secret %d does not open %s", i, opens[i])
				}
			}
		})
	}
}
