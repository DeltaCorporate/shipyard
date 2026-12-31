package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateKeepsTheFilesOfTheUser(t *testing.T) {
	source, target := filepath.Join(t.TempDir(), "manifests"), t.TempDir()
	generated := "kind: Secret\nmetadata:\n  labels:\n    managed-by: shipyard\n"
	for file, content := range map[string]string{
		"apps/blog/secrets.yaml": generated, "apps/blog/registry-secret-2.yaml": generated,
		"apps/blog/service.yaml": "x", "postgres/secrets.yaml": "kind: Secret\n",
	} {
		path := filepath.Join(source, file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateDirectory(source, target); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		"apps/blog/secrets.yaml": false, "apps/blog/registry-secret-2.yaml": false,
		"apps/blog/service.yaml": true, "postgres/secrets.yaml": true,
	} {
		if _, err := os.Stat(filepath.Join(target, file)); (err == nil) != want {
			t.Errorf("%s: %v", file, err)
		}
	}
}
