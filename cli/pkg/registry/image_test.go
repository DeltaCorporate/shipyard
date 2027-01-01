package registry

import "testing"

func TestOpens(t *testing.T) {
	for _, tc := range []struct {
		registry, image string
		want            bool
	}{
		{"ghcr.io", "ghcr.io/team/app:1", true},
		{"https://ghcr.io/", "ghcr.io/team/app@sha256:0", true},
		{"ghcr.io", "quay.io/team/app", false},
		{"ghcr.io", "nginx", false},
		{"docker.io", "nginx:1", true},
		{"docker.io", "team/app", true},
		{"docker.io", "docker.io/team/app", true},
		{"https://index.docker.io/v1/", "team/app", true},
		{"docker.io", "index.docker.io/team/app", true},
		{"ghcr.io/team", "ghcr.io/team/app:1", true},
		{"ghcr.io/team/app", "ghcr.io/team/app:1", true},
		{"ghcr.io/team", "ghcr.io/teammate/app", false},
		{"localhost:5000", "localhost:5000/app", true},
		{"localhost", "localhost/app", true},
	} {
		if got := Opens(tc.registry, tc.image); got != tc.want {
			t.Errorf("Opens(%q, %q) = %v", tc.registry, tc.image, got)
		}
	}
}

func TestRepository(t *testing.T) {
	for image, want := range map[string]string{
		"nginx":                          "docker.io/nginx",
		"docker.io/library/nginx:1":      "docker.io/nginx",
		"index.docker.io/team/app@sha:0": "docker.io/team/app",
		"localhost:5000/app":             "localhost:5000/app",
		"ghcr.io/team/app:1@sha256:0":    "ghcr.io/team/app",
	} {
		if got := Repository(image); got != want {
			t.Errorf("%s: %s, want %s", image, got, want)
		}
	}
}

func TestForImageTakesTheMostPrecise(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	for _, url := range []string{"ghcr.io/team", "ghcr.io"} {
		if err := manager.AddRegistry(url, "user of "+url, "token", true); err != nil {
			t.Fatal(err)
		}
	}
	for image, want := range map[string]string{"ghcr.io/team/app": "ghcr.io/team", "ghcr.io/other/app": "ghcr.io", "nginx": ""} {
		found, err := manager.ForImage(image)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if found != nil {
			got = found.RegistryURL
		}
		if got != want {
			t.Errorf("%s: %q, want %q", image, got, want)
		}
	}
}
