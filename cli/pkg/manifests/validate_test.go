package manifests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shipyard/cli/pkg/domains"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "paas.yaml")
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

const validApp = "app:\n  name: blog\n  image: blog:1\n"

func TestValidConfigs(t *testing.T) {
	for name, tc := range map[string]struct{ content, warning string }{
		"minimal":         {validApp, ""},
		"min above 10":    {validApp + "scaling:\n  min: 12\n", ""},
		"wildcard":        {validApp + "domains: [\"*.example.com\", example.com]\n", ""},
		"node port":       {validApp + "service:\n  type: NodePort\n  externalPort: 30080\n", ""},
		"variable":        {"app:\n  name: blog\n  image: ${IMAGE_TAG}\ncicd:\n  enabled: true\n", ""},
		"dot in the name": {"app:\n  name: my.app\n  image: a:1\n", "called myapp"},
		"space":           {"app:\n  name: My App\n  image: a:1\n", "called myapp"},
		"digit":           {"app:\n  name: _1app\n  image: a:1\n", "called app-1app"},
		"image from CI":   {"app:\n  name: blog\ncicd:\n  enabled: true\n", ""},
		"merged keys":     {"app: &a\n  name: blog\n  image: a:1\nenv: &e\n  A: b\nsecrets:\n  <<: *e\n  A: c\n", ""},
		"underscore":      {"app:\n  name: my_app\n  image: a:1\n", "called my-app"},
		"ignored build":   {validApp + "build:\n  context: .\n", "build is ignored"},
		"ignored addons":  {validApp + "addons: [redis]\n", "addons is ignored"},
		"ignored cicd ns": {validApp + "cicd:\n  namespace: x\n", "app.namespace"},
	} {
		t.Run(name, func(t *testing.T) {
			_, warnings, err := LoadValidConfig(writeConfig(t, tc.content))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(warnings, "\n"); (tc.warning == "") != (got == "") || !strings.Contains(got, tc.warning) {
				t.Errorf("warnings: %q", got)
			}
		})
	}
}

func TestInvalidConfigs(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    []string
	}{
		"all at once":  {"app:\n  port: 70000\n", []string{"app.name is missing", "app.image is missing", "app.port: 70000"}},
		"unknown key":  {validApp + "helth:\n  liveness:\n    path: /\n", []string{`line 4: unknown key "helth"`}},
		"nested key":   {validApp + "scaling:\n  minimum: 2\n", []string{`line 5: unknown key "minimum"`}},
		"repeated key": {validApp + "env:\n  A: b\nenv:\n  C: d\n", []string{`key "env" is there twice`}},
		"repeated env": {validApp + "env:\n  A: b\n  A: d\n", []string{`key "A" is there twice`}},
		"name":         {"app:\n  name: my@app\n  image: a:1\n", []string{"app.name"}},
		"path":         {"app:\n  name: ../blog\n  image: a:1\n", []string{"app.name"}},
		"dots":         {"app:\n  name: ..\n  image: a:1\n", []string{"app.name"}},
		"address":      {validApp + "domains: [10.0.0.1]\n", []string{"10.0.0.1"}},
		"long name":    {"app:\n  name: " + strings.Repeat("a", 64) + "\n  image: a:1\n", []string{"too long"}},
		"quantity":     {validApp + "resources:\n  memory: 512MB\n", []string{"resources.memory"}},
		"scaling":      {validApp + "scaling:\n  min: 5\n  max: 2\n", []string{"scaling.max (2)"}},
		"service":      {validApp + "service:\n  type: Public\n", []string{"service.type"}},
		"lost port":    {validApp + "service:\n  externalPort: 30080\n", []string{"type: NodePort"}},
		"variable":     {validApp + "env:\n  \"MY VAR\": b\n", []string{"MY VAR"}},
		"probe":        {validApp + "health:\n  liveness:\n    path: health\n", []string{"must start with /"}},
		"domain":       {validApp + "domains: [\"https://a.example.com\", B.example.com]\n", []string{"https://a.example.com", "B.example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := LoadValidConfig(writeConfig(t, tc.content))
			if err == nil {
				t.Fatal("accepted")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q is not in: %v", want, err)
				}
			}
		})
	}
}

func TestDomainsRemovedFromPaasYaml(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	deploy := func(status string, hostnames []string) {
		t.Helper()
		config := &Config{App: AppConfig{Name: "blog", Image: "blog:1", Port: 80}, Domains: hostnames}
		versions := NewVersionManager("blog")
		defer versions.Close()
		version, err := versions.GenerateVersion(config)
		if err != nil {
			t.Fatal(err)
		}
		version.Version += "-" + status + strings.Join(hostnames, "-") // several in a millisecond
		if err := versions.SaveVersion(version); err != nil {
			t.Fatal(err)
		}
		if err := versions.UpdateVersionStatus(version.Version, status); err != nil {
			t.Fatal(err)
		}
		if status == "failed" {
			return // before the ingress
		}
		if err := NewGeneratorWithVersion(config, version).UpdateIngress(); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		manager, err := domains.NewManager()
		if err != nil {
			t.Fatal(err)
		}
		defer manager.Close()
		saved, err := manager.GetDomainsForApp("blog")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, domain := range saved {
			got = append(got, domain.Hostname)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("got %v, want %q", got, want)
		}
	}
	add := func(hostname string) {
		t.Helper()
		manager, err := domains.NewManager()
		if err != nil {
			t.Fatal(err)
		}
		defer manager.Close()
		if err := manager.AddDomain("blog", hostname); err != nil {
			t.Fatal(err)
		}
	}

	deploy("success", []string{"a.example.com"})
	add("cli.example.com")
	deploy("failed", nil) // the domain is still online
	expect("a.example.com cli.example.com")
	deploy("success", nil)
	expect("cli.example.com")
	add("a.example.com") // now it is one of "domain add": only the last successful deploy counts
	deploy("success", nil)
	expect("a.example.com cli.example.com")
	deploy("success", []string{})
	expect("")
}
