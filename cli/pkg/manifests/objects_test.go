package manifests

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/shipyard/cli/pkg/domains"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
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
	if err := g.generateSecrets(dir); err != nil {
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
	var secret corev1.Secret
	read(t, filepath.Join(dir, "secrets.yaml"), 0, &secret)
	for key, want := range values {
		if got := string(secret.Data[key]); got != want {
			t.Errorf("secret %s: got %q, want %q", key, got, want)
		}
	}

	// Without secrets, the old file must not be applied again
	g.config.Secrets = nil
	if err := g.generateSecrets(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets.yaml")); !os.IsNotExist(err) {
		t.Errorf("secrets.yaml is still there: %v", err)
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
