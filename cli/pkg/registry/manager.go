package registry

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/shipyard/cli/pkg/database"
)

// Registry represents a container registry configuration
type Registry struct {
	ID          int64     `json:"id"`
	RegistryURL string    `json:"registry_url"`
	Username    string    `json:"username"`
	Password    string    `json:"password"` // Encrypted (token)
	IsDefault   bool      `json:"is_default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Manager handles registry credentials
type Manager struct {
	db  *database.DB
	key []byte // AES encryption key
}

// NewManager creates a new registry manager
func NewManager() (*Manager, error) {
	db, err := database.NewDB()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	key, err := loadKey()
	if err != nil {
		db.Close()
		return nil, err
	}
	manager := &Manager{db: db, key: key}
	if err := manager.replaceLegacyKey(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to encrypt registry passwords again: %w", err)
	}
	return manager, nil
}

// AddRegistry saves the credentials of a registry, and replaces the previous ones
func (m *Manager) AddRegistry(registryURL, username, password string, isDefault bool) error {
	// Encrypt password
	encryptedPassword, err := m.encrypt(password)
	if err != nil {
		return fmt.Errorf("failed to encrypt password: %w", err)
	}

	// Normalize registry URL
	registryURL = normalizeRegistryURL(registryURL)

	// created_at is the date of the credentials. updated_at also moves with the default registry
	query := `
		INSERT INTO registry_credentials (registry_url, username, password, is_default)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (registry_url) DO UPDATE SET
			username = excluded.username, password = excluded.password, created_at = CURRENT_TIMESTAMP,
			is_default = is_default OR excluded.is_default`

	_, err = m.db.GetConnection().Exec(query, registryURL, username, encryptedPassword, isDefault)
	if err != nil {
		return fmt.Errorf("failed to add registry: %w", err)
	}

	return nil
}

// GetRegistry gets a registry by URL
func (m *Manager) GetRegistry(registryURL string) (*Registry, error) {
	registryURL = normalizeRegistryURL(registryURL)

	query := `
		SELECT id, registry_url, username, password, is_default, created_at, updated_at
		FROM registry_credentials
		WHERE registry_url = ?`

	var registry Registry
	var encryptedPassword string

	err := m.db.GetConnection().QueryRow(query, registryURL).Scan(
		&registry.ID,
		&registry.RegistryURL,
		&registry.Username,
		&encryptedPassword,
		&registry.IsDefault,
		&registry.CreatedAt,
		&registry.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("no credentials for %s on this machine: run shipyard registry add %s first", registryURL, registryURL)
		}
		return nil, fmt.Errorf("failed to read the credentials of %s: %w", registryURL, err)
	}

	// Decrypt password
	registry.Password, err = m.decrypt(encryptedPassword)
	if err != nil {
		return nil, fmt.Errorf("cannot read the saved password of %s (%w): run shipyard registry remove %s, then add it again", registry.RegistryURL, err, registry.RegistryURL)
	}

	return &registry, nil
}

// ForImage returns the saved credentials that open an image, or nil.
func (m *Manager) ForImage(image string) (*Registry, error) {
	saved, err := m.ListRegistries()
	if err != nil {
		return nil, err
	}
	best := ""
	for _, candidate := range saved {
		if len(candidate.RegistryURL) > len(best) && Opens(candidate.RegistryURL, image) {
			best = candidate.RegistryURL
		}
	}
	if best == "" {
		return nil, nil
	}
	return m.GetRegistry(best)
}

// Opens tells whether the credentials of a registry are for an image. Those of "ghcr.io/team" only
// open the images of this team.
func Opens(registryURL, image string) bool {
	return strings.HasPrefix(Repository(image)+"/", canonical(registryURL)+"/")
}

// Same tells whether two addresses are those of the same registry.
func Same(a, b string) bool { return canonical(a) == canonical(b) }

// canonical gives one address to Docker Hub, which has several.
func canonical(registryURL string) string {
	host, path, _ := strings.Cut(normalizeRegistryURL(registryURL), "/")
	if dockerHub[host] {
		host = "docker.io"
	}
	if path == "" || path == "v1" || path == "v2" { // https://index.docker.io/v1/ is the whole registry
		return host
	}
	return host + "/" + path
}

var dockerHub = map[string]bool{"docker.io": true, "index.docker.io": true, "registry-1.docker.io": true}

// Repository returns an image with its registry, and without its tag or digest.
func Repository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if tag := strings.LastIndex(image, ":"); tag > strings.LastIndex(image, "/") {
		image = image[:tag]
	}
	host := Host(image)
	if first, rest, found := strings.Cut(image, "/"); found && (first == host || dockerHub[first]) {
		image = rest
	}
	if host == "docker.io" {
		image = strings.TrimPrefix(image, "library/")
	}
	return host + "/" + image
}

// ListRegistries lists all registries
func (m *Manager) ListRegistries() ([]Registry, error) {
	query := `
		SELECT id, registry_url, username, password, is_default, created_at, updated_at
		FROM registry_credentials
		ORDER BY is_default DESC, registry_url`

	rows, err := m.db.GetConnection().Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to query registries: %w", err)
	}
	defer rows.Close()

	var registries []Registry
	for rows.Next() {
		var registry Registry
		var encryptedPassword string

		err := rows.Scan(
			&registry.ID,
			&registry.RegistryURL,
			&registry.Username,
			&encryptedPassword,
			&registry.IsDefault,
			&registry.CreatedAt,
			&registry.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan registry row: %w", err)
		}

		// Don't decrypt password for listing (security)
		registry.Password = "***"
		registries = append(registries, registry)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating registry rows: %w", err)
	}

	return registries, nil
}

// RemoveRegistry removes a registry
func (m *Manager) RemoveRegistry(registryURL string) error {
	registryURL = normalizeRegistryURL(registryURL)

	query := `DELETE FROM registry_credentials WHERE registry_url = ?`

	result, err := m.db.GetConnection().Exec(query, registryURL)
	if err != nil {
		return fmt.Errorf("failed to remove registry: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("registry %s not found", registryURL)
	}

	return nil
}

// SetDefaultRegistry sets a registry as default
func (m *Manager) SetDefaultRegistry(registryURL string) error {
	registryURL = normalizeRegistryURL(registryURL)

	query := `UPDATE registry_credentials SET is_default = 1 WHERE registry_url = ?`

	result, err := m.db.GetConnection().Exec(query, registryURL)
	if err != nil {
		return fmt.Errorf("failed to set default registry: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("registry %s not found", registryURL)
	}

	return nil
}

// Close closes the database connection
func (m *Manager) Close() error {
	return m.db.Close()
}

// encrypt encrypts a string using AES
func (m *Manager) encrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(m.key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// decrypt decrypts a string using AES
func (m *Manager) decrypt(ciphertext string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}

	block, err := aes.NewCipher(m.key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertextBytes := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertextBytes, nil)
	if err != nil {
		return "", err
	}

	return string(plaintext), nil
}

// normalizeRegistryURL normalizes a registry URL
func normalizeRegistryURL(registryURL string) string {
	// Remove protocol
	registryURL = strings.TrimPrefix(registryURL, "https://")
	registryURL = strings.TrimPrefix(registryURL, "http://")

	// Handle Docker Hub special case
	if registryURL == "docker.io" || registryURL == "index.docker.io" || registryURL == "" {
		return "docker.io"
	}

	return strings.TrimSuffix(registryURL, "/")
}

// Host returns the registry that an image comes from, "docker.io" when it does not name one.
func Host(image string) string {
	host, _, found := strings.Cut(image, "/")
	switch {
	case !found || !strings.ContainsAny(host, ".:") && host != "localhost":
		return "docker.io"
	case dockerHub[host]:
		return "docker.io"
	}
	return host
}

// CreateDockerConfigSecret creates Docker config for imagePullSecrets
func (m *Manager) CreateDockerConfigSecret(registry *Registry) (map[string]interface{}, error) {
	// Create Docker config format
	auth := base64.StdEncoding.EncodeToString([]byte(registry.Username + ":" + registry.Password))

	config := map[string]interface{}{
		"auths": map[string]interface{}{
			registry.RegistryURL: map[string]interface{}{
				"username": registry.Username,
				"password": registry.Password,
				"auth":     auth,
			},
		},
	}

	return config, nil
}
