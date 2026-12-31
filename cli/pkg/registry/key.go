package registry

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shipyard/cli/pkg/config"
)

const keySize = 32

// legacyKey encrypted the passwords of older versions. It is public, so it protects nothing:
// it only serves to encrypt them again with the key of this machine.
func legacyKey() []byte {
	key := make([]byte, keySize)
	copy(key, "shipyard-secret-key-32-bytes!!!")
	return key
}

// loadKey returns the key of this machine, and creates it the first time.
func loadKey() ([]byte, error) {
	dir, err := config.GetShipyardDir()
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "registry.key")
	key, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		if err := createKey(dir, file); err != nil {
			return nil, fmt.Errorf("failed to create %s: %w", file, err)
		}
		key, err = os.ReadFile(file)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the encryption key: %w", err)
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("%s is damaged: remove it, then add your registries again", file)
	}
	return key, nil
}

// createKey writes a random key, unless another command just did.
func createKey(dir, file string) error {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	// A complete file, then a link: nobody can read half a key
	temp, err := os.CreateTemp(dir, "registry.key-*") // only its owner can read it
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(key); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	err = os.Link(temp.Name(), file)
	if err == nil || errors.Is(err, os.ErrExist) {
		return nil
	}
	// Some file systems have no links
	direct, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := direct.Write(key); err != nil {
		direct.Close()
		return err
	}
	return direct.Close()
}

// replaceLegacyKey encrypts again the passwords that an older version saved.
func (m *Manager) replaceLegacyKey() error {
	// This setting only applies to one connection
	ctx := context.Background()
	conn, err := m.db.GetConnection().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA secure_delete = ON"); err != nil { // overwrite the old passwords
		return err
	}
	rows, err := conn.QueryContext(ctx, "SELECT id, password FROM registry_credentials")
	if err != nil {
		return err
	}
	old := &Manager{key: legacyKey()}
	replaced := map[int64][2]string{}
	for rows.Next() {
		var id int64
		var encrypted string
		if err := rows.Scan(&id, &encrypted); err != nil {
			rows.Close()
			return err
		}
		password, err := old.decrypt(encrypted)
		if err != nil {
			continue // it already has the new key
		}
		again, err := m.encrypt(password)
		if err != nil {
			rows.Close()
			return err
		}
		replaced[id] = [2]string{encrypted, again}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil || len(replaced) == 0 {
		return err
	}

	for id, change := range replaced {
		// Unless another command changed it in the meantime
		if _, err := conn.ExecContext(ctx, "UPDATE registry_credentials SET password = ? WHERE id = ? AND password = ?",
			change[1], id, change[0]); err != nil {
			return err
		}
	}
	fmt.Fprintln(os.Stderr, "🔐 Registry passwords are now encrypted with a key of this machine. Older versions used a public key: renew the tokens saved with them.")
	return nil
}
