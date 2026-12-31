package registry

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shipyard/cli/pkg/database"
)

// A machine used by an older version: secrets in the history and in manifests, a public key, and
// files that every account can read.
func TestUpgradeFromAnOlderVersion(t *testing.T) {
	home := filepath.Join(t.TempDir(), "me [work]")
	t.Setenv("HOME", home)
	manifests := filepath.Join(home, ".shipyard", "manifests")
	app := filepath.Join(manifests, "apps", "blog")
	if err := os.MkdirAll(app, 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"secrets.yaml", "registry-secret.yaml", "registry-secret-2.yaml", "service.yaml"} {
		if err := os.WriteFile(filepath.Join(app, file), []byte("managed-by: shipyard"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	file := filepath.Join(manifests, "shipyard.db")
	schema, err := database.ReadSchema()
	if err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := (&Manager{key: legacyKey()}).encrypt("registry-token")
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{schema, "INSERT INTO apps (name) VALUES ('blog')",
		fmt.Sprintf("INSERT INTO registry_credentials (registry_url, username, password) VALUES ('ghcr.io', 'me', '%s')", encrypted)}
	for i := 0; i < 50; i++ { // enough for free pages
		statements = append(statements, fmt.Sprintf(`INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (1, 'v%d', 'blog:1', '1', 'h', '{"App":{"Name":"blog"},"Env":{"A":"b"},"Secrets":{"DB_PASSWORD":"%s"}}', 'hash', 'success')`,
			i, strings.Repeat("hunter2-test", 50)))
	}
	statements = append(statements, "DELETE FROM deployments WHERE id > 25")
	for _, statement := range statements {
		if _, err := old.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	for run := 0; run < 2; run++ {
		manager, err := NewManager()
		if err != nil {
			t.Fatal(err)
		}
		saved, err := manager.GetRegistry("ghcr.io")
		if err != nil || saved.Password != "registry-token" {
			t.Errorf("got %+v, %v", saved, err)
		}
		var count int
		if err := manager.db.GetConnection().QueryRow(`SELECT count(*) FROM deployments
			WHERE config_json = '{"App":{"Name":"blog"},"Env":{"A":"b"}}' AND config_hash = ''`).Scan(&count); err != nil || count != 25 {
			t.Errorf("%d clean deployments left, %v", count, err)
		}
		if err := manager.Close(); err != nil {
			t.Fatal(err)
		}
	}

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("hunter2")) || bytes.Contains(data, []byte(encrypted)) {
		t.Error("the database file still has the secrets")
	}
	left, err := os.ReadDir(app)
	if err != nil || len(left) != 1 || left[0].Name() != "service.yaml" {
		t.Errorf("manifests left: %v, %v", left, err)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(home, ".shipyard"): 0700, file: 0600, filepath.Join(home, ".shipyard", "registry.key"): 0600,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("rights of %s: %v, %v", path, info, err)
		}
	}
}

func TestEveryCommandGetsTheSameKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	keys := make([][]byte, 20)
	var wait sync.WaitGroup
	for i := range keys {
		i := i
		wait.Add(1)
		go func() {
			defer wait.Done()
			var err error
			if keys[i], err = loadKey(); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	for _, key := range keys {
		if !bytes.Equal(key, keys[0]) || bytes.Equal(key, legacyKey()) {
			t.Fatal("not one private key")
		}
	}
}

// For example a database restored on another machine without its key.
func TestAnotherKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.AddRegistry("ghcr.io", "me", "registry-token", false); err != nil {
		t.Fatal(err)
	}
	manager.key = bytes.Repeat([]byte("x"), keySize)
	if _, err := manager.GetRegistry("ghcr.io"); err == nil || !strings.Contains(err.Error(), "registry remove ghcr.io") {
		t.Errorf("got %v", err)
	}
}
