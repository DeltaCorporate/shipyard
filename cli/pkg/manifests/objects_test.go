package manifests

import (
	"bytes"
	"encoding/base64"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shipyard/cli/pkg/domains"
	"github.com/shipyard/cli/pkg/registry"
	appsv1 "k8s.io/api/apps/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"
)

// read decodes one document of a manifest, and refuses fields that Kubernetes does not know.
func read(t *testing.T, file string, index int, into interface{}) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	documents := bytes.Split(data, []byte("\n---\n"))
	if err := yaml.UnmarshalStrict(documents[index], into); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
}

func TestAnyValueSurvives(t *testing.T) {
	values := map[string]string{
		"QUOTE":     `say "hi" and 'bye'`,
		"LINES":     "one\ntwo\n",
		"DOCUMENT":  "a\n---\nkind: Secret\n",
		"BACKSLASH": `C:\new\table`,
		"YAML":      "{{ .App }}: [*a, &b, #c]",
		"NUMBER":    "0123",
		"BOOL":      "yes",
		"EMPTY":     "",
		"ACCENT":    "déjà 🚀",
	}
	dir := t.TempDir()
	g := &Generator{outputDir: dir, config: &Config{
		App:       AppConfig{Name: "blog", Image: "blog:1", Port: 80},
		Resources: ResourcesConfig{CPU: "100m", Memory: "128Mi"},
		Scaling:   ScalingConfig{Min: 1, Max: 1},
		Env:       values, Secrets: values,
	}}
	if err := g.generateDeployment(dir); err != nil {
		t.Fatal(err)
	}

	var deployment appsv1.Deployment
	read(t, filepath.Join(dir, "deployment.yaml"), 0, &deployment)
	env := deployment.Spec.Template.Spec.Containers[0].Env
	if len(env) != len(values) {
		t.Errorf("%d variables, want %d", len(env), len(values))
	}
	for i, variable := range env {
		if variable.Value != values[variable.Name] {
			t.Errorf("%s: got %q, want %q", variable.Name, variable.Value, values[variable.Name])
		}
		if i > 0 && env[i-1].Name > variable.Name {
			t.Error("variables are not sorted: each deploy would restart the app")
		}
	}
	for key, want := range values {
		if got := string(g.appSecret().Data[key]); got != want {
			t.Errorf("secret %s: got %q, want %q", key, got, want)
		}
	}
}

func TestProbes(t *testing.T) {
	open := probe(ProbeConfig{}, 80, 30, 10)
	if open.HTTPGet != nil || open.TCPSocket.Port.IntValue() != 80 || open.InitialDelaySeconds != 30 || open.PeriodSeconds != 10 {
		t.Errorf("without a path: %+v", open)
	}
	http := probe(ProbeConfig{Path: "/up", Port: 81, InitialDelaySeconds: 1, PeriodSeconds: 2}, 80, 30, 10)
	if http.TCPSocket != nil || http.HTTPGet.Path != "/up" || http.HTTPGet.Port.IntValue() != 81 || http.InitialDelaySeconds != 1 || http.PeriodSeconds != 2 {
		t.Errorf("with a path: %+v", http)
	}
}

func TestWildcardIngress(t *testing.T) {
	g := &Generator{config: &Config{App: AppConfig{Name: "blog", Port: 80}}}
	file := filepath.Join(t.TempDir(), "ingress.yaml")
	if err := writeManifest(file, g.ingress([]domains.Domain{{Hostname: "*.example.com", BaseDomain: "example.com", Path: "/", SSLEnabled: true}})); err != nil {
		t.Fatal(err)
	}
	var ingress networkingv1.Ingress
	read(t, file, 0, &ingress)
	if ingress.Spec.Rules[0].Host != "*.example.com" || ingress.Spec.TLS[0].Hosts[0] != "*.example.com" {
		t.Errorf("%+v", ingress.Spec)
	}
}

// search returns the files under a directory that contain one of the texts.
func search(t *testing.T, dir string, texts ...string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		for _, text := range texts {
			if bytes.Contains(data, []byte(text)) || bytes.Contains(data, []byte(base64.StdEncoding.EncodeToString([]byte(text)))) {
				found = append(found, file)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestSecretsNeverTouchTheDisk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	registries, err := registry.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	defer registries.Close()
	if err := registries.AddRegistry("ghcr.io", "me", "registry-token", false); err != nil {
		t.Fatal(err)
	}
	saved, err := registries.GetRegistry("ghcr.io")
	if err != nil || saved.Password != "registry-token" {
		t.Fatalf("got %+v, %v", saved, err)
	}

	config := &Config{
		App:       AppConfig{Name: "blog", Image: "blog:1", Port: 80},
		Resources: ResourcesConfig{CPU: "100m", Memory: "128Mi"},
		Scaling:   ScalingConfig{Min: 1, Max: 1},
		Secrets:   map[string]string{"DB_PASSWORD": "hunter2-test"},
	}
	versions := NewVersionManager("blog")
	defer versions.Close()
	version, err := versions.GenerateVersion(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := versions.SaveVersion(version); err != nil {
		t.Fatal(err)
	}
	g := NewGeneratorWithVersion(config, version)
	if err := g.GenerateAppManifests(); err != nil {
		t.Fatal(err)
	}
	manager, err := registry.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := g.useRegistry(manager, g.registrySecretName(0), saved); err != nil {
		t.Fatal(err)
	}

	if found := search(t, home, "hunter2-test", "registry-token"); len(found) > 0 {
		t.Errorf("secrets are in %v", found)
	}
	if config.Secrets["DB_PASSWORD"] != "hunter2-test" {
		t.Error("saving the history removed the secrets of the deploy itself")
	}
	manifests, err := g.Secrets()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"blog-secrets", "aHVudGVyMi10ZXN0", "blog-registry-secret", "dockerconfigjson"} {
		if !strings.Contains(string(manifests), want) {
			t.Errorf("%s does not go to the cluster:\n%s", want, manifests)
		}
	}
	info, err := os.Stat(filepath.Join(home, ".shipyard"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Errorf("rights: %v, %v", info.Mode(), err)
	}
}
