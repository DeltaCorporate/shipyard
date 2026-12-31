package database

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shipyard/cli/pkg/config"
)

// Version 1 of the database has no secrets from paas.yaml.
const schemaVersion = 1

// IsSecretManifest tells whether an older version of Shipyard wrote secrets in this file. Users
// may have their own files with these names.
func IsSecretManifest(file string) (bool, error) {
	name := filepath.Base(file)
	if name != "secrets.yaml" && !(strings.HasPrefix(name, "registry-secret") && strings.HasSuffix(name, ".yaml")) {
		return false, nil
	}
	data, err := os.ReadFile(file)
	return bytes.Contains(data, []byte("managed-by: shipyard")), err
}

// removeStoredSecrets erases the secrets that older versions kept in the deployment history and
// in the manifests. They come from paas.yaml, and the cluster has them.
func (db *DB) removeStoredSecrets() error {
	// These settings only apply to one connection
	ctx := context.Background()
	conn, err := db.conn.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= schemaVersion {
		return nil
	}

	appsDir, err := config.GetAppsDir()
	if err != nil {
		return err
	}
	err = filepath.WalkDir(appsDir, func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			var secret bool
			if secret, err = IsSecretManifest(file); secret {
				err = os.Remove(file)
			}
		}
		if os.IsNotExist(err) {
			return nil // another command just removed it
		}
		return err
	})
	if err != nil {
		return err
	}

	for _, statement := range []string{
		"PRAGMA secure_delete = ON",
		// The hash covered the secrets too, and nothing reads it
		`UPDATE deployments SET config_hash = '',
			config_json = json_remove(config_json, '$.Secrets', '$.secrets') WHERE json_valid(config_json)`,
		"VACUUM", // SQLite keeps old content in free pages
		fmt.Sprintf("PRAGMA user_version = %d", schemaVersion),
	} {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
