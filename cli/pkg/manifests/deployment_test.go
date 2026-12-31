package manifests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/yaml"
)

const digest = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func TestExtractImageTag(t *testing.T) {
	for image, want := range map[string]string{
		"nginx":                              "latest",
		"nginx:1.21":                         "1.21",
		"localhost:5000/app":                 "latest",
		"localhost:5000/team/app:2.3":        "2.3",
		"ghcr.io/user/app@" + digest:         digest,
		"localhost:5000/app:1.0@" + digest:   "1.0",
		"registry.example.com:5000/app:v1.0": "v1.0",
	} {
		if got := extractImageTag(image); got != want {
			t.Errorf("extractImageTag(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestVersionsInTheSameSecondAreUnique(t *testing.T) {
	first := defaultVersionGenerator()
	time.Sleep(2 * time.Millisecond)
	if second := defaultVersionGenerator(); first == second {
		t.Errorf("both versions are %s", first)
	}
}

// Kubernetes refuses the whole Deployment when a single label value is invalid.
func TestDeploymentLabelsAreValid(t *testing.T) {
	for _, zone := range []string{"UTC", "Europe/Paris", "America/New_York", "Asia/Kolkata"} {
		for _, image := range []string{"nginx:1.21", "localhost:5000/app", "ghcr.io/user/app@" + digest} {
			t.Run(zone+" "+image, func(t *testing.T) {
				location, err := time.LoadLocation(zone)
				if err != nil {
					t.Skip(err)
				}
				now := time.Date(2026, 12, 31, 2, 43, 31, 0, location)
				config := &Config{
					App:       AppConfig{Name: "web", Image: image, Port: 80},
					Resources: ResourcesConfig{CPU: "100m", Memory: "128Mi"},
					Scaling:   ScalingConfig{Min: 1, Max: 1},
				}
				dir := t.TempDir()
				g := &Generator{config: config, outputDir: dir, version: &DeploymentVersion{
					Version: "v1", ImageTag: extractImageTag(image), ImageHash: "abc", Timestamp: now, RollbackTo: "v0",
				}}
				if err := g.generateDeployment(dir); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(dir, "deployment.yaml"))
				if err != nil {
					t.Fatal(err)
				}

				var deployment appsv1.Deployment
				if err := yaml.Unmarshal([]byte(strings.Split(string(data), "\n---")[0]), &deployment); err != nil {
					t.Fatalf("invalid YAML: %v\n%s", err, data)
				}
				for key, value := range deployment.Labels {
					if errs := validation.IsValidLabelValue(value); len(errs) > 0 {
						t.Errorf("label %s=%q is invalid: %v", key, value, errs)
					}
				}
				deployedAt, err := time.Parse(time.RFC3339, deployment.Annotations["shipyard.deployed-at"])
				if err != nil || !deployedAt.Equal(now) {
					t.Errorf("deployed-at is %v (%v), want %v", deployedAt, err, now)
				}
				if got := deployment.Spec.Template.Spec.Containers[0].Image; got != image {
					t.Errorf("image is %q, want %q", got, image)
				}
			})
		}
	}
}

// Dates are stored with the local time zone, so their text does not sort.
func TestHistoryOrderDoesNotDependOnTheTimeZone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	vm := NewVersionManager("blog")
	defer vm.Close()

	first := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i, zone := range []int{5, -5} {
		version, err := vm.GenerateVersion(&Config{App: AppConfig{Name: "blog", Image: "blog:1"}})
		if err != nil {
			t.Fatal(err)
		}
		version.Version = fmt.Sprintf("v%d", i+1)
		version.Timestamp = first.Add(time.Duration(i) * time.Minute).In(time.FixedZone("", zone*3600))
		if err := vm.SaveVersion(version); err != nil {
			t.Fatal(err)
		}
	}

	versions, err := vm.ListVersions(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].Version != "v2" {
		t.Errorf("the newest version is not first: %+v", versions)
	}
}

func TestSecretsChecksum(t *testing.T) {
	first := secretsChecksum(map[string]string{"A": "1", "B": "2"})
	if first == "" || first != secretsChecksum(map[string]string{"B": "2", "A": "1"}) {
		t.Errorf("the checksum is not stable: %q", first)
	}
	if first == secretsChecksum(map[string]string{"A": "1", "B": "3"}) {
		t.Error("a new value does not restart the app")
	}
	if secretsChecksum(nil) != "" {
		t.Error("an app without secrets has a checksum")
	}
}
