package manifests

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/k8s"
)

// DeploymentVersion represents a deployment version (keeping same struct)
type DeploymentVersion struct {
	ID           int64      `json:"id"`
	Version      string     `json:"version"`
	Image        string     `json:"image"`
	ImageTag     string     `json:"image_tag"`
	ImageHash    string     `json:"image_hash"`
	Timestamp    time.Time  `json:"timestamp"`
	Config       *Config    `json:"config"`
	ConfigHash   string     `json:"config_hash"`
	Status       string     `json:"status"` // pending, success, failed
	RollbackTo   string     `json:"rollback_to,omitempty"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	Live         *LiveState `json:"-"` // only GetVersionByIdentifier reads it. nil: not known
}

// VersionGenerator is a function that generates a version string
type VersionGenerator func() string

// defaultVersionGenerator generates a version based on the current time. It uses
// milliseconds because versions must be unique, even for two deploys in the same second.
func defaultVersionGenerator() string {
	return fmt.Sprintf("v%d", time.Now().UnixMilli())
}

// VersionManager handles deployment versioning with SQLite
type VersionManager struct {
	appName          string
	db               *database.DB
	versionGenerator VersionGenerator
}

// NewVersionManager creates a new version manager with SQLite backend
func NewVersionManager(appName string) *VersionManager {
	db, err := database.NewDB()
	if err != nil {
		// In a real implementation, we'd handle this error better
		panic(fmt.Sprintf("Failed to initialize database: %v", err))
	}

	return &VersionManager{
		appName:          appName,
		db:               db,
		versionGenerator: defaultVersionGenerator,
	}
}

// GenerateVersion creates a new deployment version
func (vm *VersionManager) GenerateVersion(config *Config) (*DeploymentVersion, error) {
	// Generate version using the version generator
	now := time.Now().UTC()
	version := vm.versionGenerator()

	// Extract image tag from image
	imageTag := extractImageTag(config.App.Image)

	// Generate config hash
	configHash, err := vm.generateConfigHash(config)
	if err != nil {
		return nil, fmt.Errorf("failed to generate config hash: %w", err)
	}

	deployVersion := &DeploymentVersion{
		Version:    version,
		Image:      config.App.Image,
		ImageTag:   imageTag,
		ImageHash:  imageDigest(config.App.Image), // SaveLive adds the one that the cluster pulled
		Timestamp:  now,
		Config:     config,
		ConfigHash: configHash,
		Status:     "pending",
	}

	return deployVersion, nil
}

// SaveVersion saves a deployment version to the database
func (vm *VersionManager) SaveVersion(version *DeploymentVersion) error {
	// Get or create app
	appID, err := vm.db.GetOrCreateApp(vm.appName)
	if err != nil {
		return fmt.Errorf("failed to get/create app: %w", err)
	}

	// Serialize config to JSON
	config := *version.Config
	config.Secrets = nil // a rollback takes those of paas.yaml
	configJSON, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	// Insert deployment record
	query := `
		INSERT INTO deployments (
			app_id, version, image, image_tag, image_hash,
			config_json, config_hash, status, rollback_to_version,
			deployed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	result, err := vm.db.GetConnection().Exec(
		query,
		appID,
		version.Version,
		version.Image,
		version.ImageTag,
		version.ImageHash,
		string(configJSON),
		version.ConfigHash,
		version.Status,
		version.RollbackTo,
		version.Timestamp.UTC(), // the driver cannot read every time zone back
	)
	if err != nil {
		return fmt.Errorf("failed to save deployment version: %w", err)
	}

	// Get the inserted ID
	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("failed to get deployment ID: %w", err)
	}

	version.ID = id
	fmt.Printf("📝 Saved deployment version: %s (ID: %d)\n", version.Version, version.ID)
	return nil
}

// LoadVersionHistory loads deployment history from database
func (vm *VersionManager) LoadVersionHistory() ([]*DeploymentVersion, error) {
	query := `
		SELECT 
			id, version, image, image_tag, image_hash,
			config_json, config_hash, status, rollback_to_version,
			deployed_at, completed_at, error_message
		FROM deployment_history 
		WHERE app_name = ?
		ORDER BY id DESC
		LIMIT 50`

	rows, err := vm.db.GetConnection().Query(query, vm.appName)
	if err != nil {
		return nil, fmt.Errorf("failed to query deployment history: %w", err)
	}
	defer rows.Close()

	var versions []*DeploymentVersion
	for rows.Next() {
		var version DeploymentVersion
		var configJSON string
		var rollbackTo *string
		var completedAt *time.Time
		var errorMessage *string

		err := rows.Scan(
			&version.ID,
			&version.Version,
			&version.Image,
			&version.ImageTag,
			&version.ImageHash,
			&configJSON,
			&version.ConfigHash,
			&version.Status,
			&rollbackTo,
			&version.Timestamp,
			&completedAt,
			&errorMessage,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan deployment row: %w", err)
		}

		// Deserialize config
		var config Config
		if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
			return nil, fmt.Errorf("failed to unmarshal config: %w", err)
		}
		version.Config = &config

		// Handle nullable fields
		if rollbackTo != nil {
			version.RollbackTo = *rollbackTo
		}
		if completedAt != nil {
			version.CompletedAt = completedAt
		}
		if errorMessage != nil {
			version.ErrorMessage = *errorMessage
		}

		versions = append(versions, &version)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating deployment rows: %w", err)
	}

	return versions, nil
}

// UpdateVersionStatus updates the status of a deployment version
func (vm *VersionManager) UpdateVersionStatus(version, status string) error {
	now := time.Now().UTC()

	query := `
		UPDATE deployments 
		SET status = ?, completed_at = ?
		WHERE version = ? AND app_id = (SELECT id FROM apps WHERE name = ?)`

	result, err := vm.db.GetConnection().Exec(query, status, now, version, vm.appName)
	if err != nil {
		return fmt.Errorf("failed to update deployment status: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("deployment version %s not found", version)
	}

	return nil
}

// UpdateVersionError marks a deployment as failed. It keeps the first line of the reason: the
// next ones quote the logs of the app, which can be sensitive, and the dashboard shows this.
func (vm *VersionManager) UpdateVersionError(version, errorMessage string) error {
	errorMessage = strings.SplitN(errorMessage, "\n", 2)[0]
	query := `
		UPDATE deployments 
		SET status = 'failed', completed_at = ?, error_message = ?
		WHERE version = ? AND app_id = (SELECT id FROM apps WHERE name = ?)`

	_, err := vm.db.GetConnection().Exec(query, time.Now().UTC(), errorMessage, version, vm.appName)
	if err != nil {
		return fmt.Errorf("failed to update deployment error: %w", err)
	}

	return nil
}

// GetLatestSuccessfulVersion returns the latest successful deployment
func (vm *VersionManager) GetLatestSuccessfulVersion() (*DeploymentVersion, error) {
	query := `
		SELECT 
			id, version, image, image_tag, image_hash,
			config_json, config_hash, status, rollback_to_version,
			deployed_at, completed_at, error_message
		FROM deployment_history 
		WHERE app_name = ? AND status = 'success'
		ORDER BY id DESC
		LIMIT 1`

	var version DeploymentVersion
	var configJSON string
	var rollbackTo *string
	var completedAt *time.Time
	var errorMessage *string

	err := vm.db.GetConnection().QueryRow(query, vm.appName).Scan(
		&version.ID,
		&version.Version,
		&version.Image,
		&version.ImageTag,
		&version.ImageHash,
		&configJSON,
		&version.ConfigHash,
		&version.Status,
		&rollbackTo,
		&version.Timestamp,
		&completedAt,
		&errorMessage,
	)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return nil, fmt.Errorf("no successful deployment found")
		}
		return nil, fmt.Errorf("failed to get latest successful version: %w", err)
	}

	// Deserialize config
	var config Config
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	version.Config = &config

	// Handle nullable fields
	if rollbackTo != nil {
		version.RollbackTo = *rollbackTo
	}
	if completedAt != nil {
		version.CompletedAt = completedAt
	}
	if errorMessage != nil {
		version.ErrorMessage = *errorMessage
	}

	return &version, nil
}

// GetVersionByIdentifier returns a version by version string or image tag. Several versions
// can have the same tag: one that worked comes first.
func (vm *VersionManager) GetVersionByIdentifier(identifier string) (*DeploymentVersion, error) {
	query := `
		SELECT 
			id, version, image, image_tag, image_hash,
			config_json, config_hash, status, rollback_to_version,
			deployed_at, completed_at, error_message
		FROM deployment_history 
		WHERE app_name = ? AND (version = ? OR image_tag = ?)
		ORDER BY status = 'success' DESC, id DESC
		LIMIT 1`

	var version DeploymentVersion
	var configJSON string
	var rollbackTo *string
	var completedAt *time.Time
	var errorMessage *string

	err := vm.db.GetConnection().QueryRow(query, vm.appName, identifier, identifier).Scan(
		&version.ID,
		&version.Version,
		&version.Image,
		&version.ImageTag,
		&version.ImageHash,
		&configJSON,
		&version.ConfigHash,
		&version.Status,
		&rollbackTo,
		&version.Timestamp,
		&completedAt,
		&errorMessage,
	)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return nil, fmt.Errorf("version %s not found", identifier)
		}
		return nil, fmt.Errorf("failed to get version by identifier: %w", err)
	}

	// Deserialize config
	var config Config
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	version.Config = &config
	var saved struct{ Live *LiveState }
	if err := json.Unmarshal([]byte(configJSON), &saved); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	version.Live = saved.Live

	// Handle nullable fields
	if rollbackTo != nil {
		version.RollbackTo = *rollbackTo
	}
	if completedAt != nil {
		version.CompletedAt = completedAt
	}
	if errorMessage != nil {
		version.ErrorMessage = *errorMessage
	}

	return &version, nil
}

// ListVersions returns formatted version history
func (vm *VersionManager) ListVersions(limit int) ([]*DeploymentVersion, error) {
	return vm.listVersions("", limit)
}

// ListSuccessfulVersions returns the versions that worked, newest first
func (vm *VersionManager) ListSuccessfulVersions(limit int) ([]*DeploymentVersion, error) {
	return vm.listVersions(" AND status = 'success'", limit)
}

func (vm *VersionManager) listVersions(condition string, limit int) ([]*DeploymentVersion, error) {
	query := `
		SELECT 
			id, version, image, image_tag, image_hash,
			config_json, config_hash, status, rollback_to_version,
			deployed_at, completed_at, error_message
		FROM deployment_history 
		WHERE app_name = ?` + condition + `
		ORDER BY id DESC`

	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}

	rows, err := vm.db.GetConnection().Query(query, vm.appName)
	if err != nil {
		return nil, fmt.Errorf("failed to query deployment versions: %w", err)
	}
	defer rows.Close()

	var versions []*DeploymentVersion
	for rows.Next() {
		var version DeploymentVersion
		var configJSON string
		var rollbackTo *string
		var completedAt *time.Time
		var errorMessage *string

		err := rows.Scan(
			&version.ID,
			&version.Version,
			&version.Image,
			&version.ImageTag,
			&version.ImageHash,
			&configJSON,
			&version.ConfigHash,
			&version.Status,
			&rollbackTo,
			&version.Timestamp,
			&completedAt,
			&errorMessage,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan version row: %w", err)
		}

		// We don't need to deserialize config for listing
		// Just set it to nil to save memory
		version.Config = nil

		// Handle nullable fields
		if rollbackTo != nil {
			version.RollbackTo = *rollbackTo
		}
		if completedAt != nil {
			version.CompletedAt = completedAt
		}
		if errorMessage != nil {
			version.ErrorMessage = *errorMessage
		}

		versions = append(versions, &version)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating version rows: %w", err)
	}

	return versions, nil
}

// publishedDomains returns the domains that paas.yaml had in the last successful deployment before
// a version, and in the failed ones since then.
func (vm *VersionManager) publishedDomains(version string) ([]string, error) {
	rows, err := vm.db.GetConnection().Query(`
		SELECT config_json, status FROM deployment_history
		WHERE app_name = ? AND version <> ? ORDER BY id DESC`, vm.appName, version)
	if err != nil {
		return nil, fmt.Errorf("failed to read the previous deployments: %w", err)
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var configJSON, status string
		if err := rows.Scan(&configJSON, &status); err != nil {
			return nil, fmt.Errorf("failed to read the previous deployments: %w", err)
		}
		var config Config
		if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
			return nil, fmt.Errorf("failed to read the previous deployments: %w", err)
		}
		found = append(found, config.Domains...)
		if status == "success" {
			break
		}
	}
	return found, rows.Err()
}

// Close closes the database connection
func (vm *VersionManager) Close() error {
	return vm.db.Close()
}

// LiveState is what the cluster ran for a version and that its paas.yaml does not tell. A rollback
// restores it. It has no credentials.
type LiveState struct {
	Domains     []string // with those of "shipyard domain add". nil: not known
	PullSecrets map[string]k8s.RegistryAccount
}

// SaveLive keeps what the cluster runs for a version. The digest can be "".
func (vm *VersionManager) SaveLive(version, digest string, live *LiveState) error {
	data, err := json.Marshal(live)
	if err != nil {
		return err
	}
	// Inside config_json, because older versions of Shipyard ignore it there
	_, err = vm.db.GetConnection().Exec(`
		UPDATE deployments SET image_hash = ?, config_json = json_set(config_json, '$.Live', json(?))
		WHERE version = ? AND app_id = (SELECT id FROM apps WHERE name = ?)`, digest, string(data), version, vm.appName)
	if err != nil {
		return fmt.Errorf("failed to save the state of the deployment: %w", err)
	}
	return nil
}

// PreviousVersion returns where "rollback --previous" goes: the last deployment that worked, or
// the one before when the latest deployment itself worked. A rollback that failed starts again.
func (vm *VersionManager) PreviousVersion() (*DeploymentVersion, error) {
	versions, err := vm.ListVersions(0)
	if err != nil {
		return nil, err
	}
	for i, version := range versions {
		if i == 0 && version.Status != "success" && version.RollbackTo != "" {
			return vm.GetVersionByIdentifier(version.RollbackTo)
		}
		if i > 0 && version.Status == "success" {
			return vm.GetVersionByIdentifier(version.Version)
		}
	}
	return nil, fmt.Errorf("no deployment worked before the latest one")
}

// imageDigest returns the digest of an image reference, or "".
func imageDigest(image string) string {
	_, digest, _ := strings.Cut(image, "@")
	return digest
}

// PinnedImage returns the exact image of a version: a tag such as latest can lead to another one
// since then. It reports false when the digest is not known.
func (v *DeploymentVersion) PinnedImage() (string, bool) {
	if imageDigest(v.Image) != "" {
		return v.Image, true
	}
	// Older versions saved a hash of the name there
	if !strings.HasPrefix(v.ImageHash, "sha256:") {
		return v.Image, false
	}
	return v.Image + "@" + v.ImageHash, true
}

// RestoredConfig returns the whole configuration of a version, for the app that paas.yaml
// describes now. The app stays in its namespace. The secrets are those of paas.yaml, because the
// history does not keep them.
func (v *DeploymentVersion) RestoredConfig(current *Config) (*Config, error) {
	config := *v.Config
	config.App.Name = current.App.Name
	config.App.Namespace = current.App.Namespace
	config.App.Image, _ = v.PinnedImage()
	config.CICD = current.CICD
	config.Secrets = current.Secrets
	if problems := config.problems(); len(problems) > 0 {
		return nil, fmt.Errorf("the configuration of %s cannot be used any more:\n   - %s", v.Version, strings.Join(problems, "\n   - "))
	}
	return &config, nil
}

// generateConfigHash creates a hash for the configuration
func (vm *VersionManager) generateConfigHash(config *Config) (string, error) {
	// Create a copy without dynamic fields
	configCopy := *config
	configCopy.Secrets = nil // a hash helps to guess them

	// Convert to JSON for consistent hashing
	data, err := json.Marshal(configCopy)
	if err != nil {
		return "", err
	}

	hash := sha256.Sum256(data)
	return fmt.Sprintf("%x", hash)[:12], nil
}

// extractImageTag returns the tag of an image reference, or its digest when it has no tag.
func extractImageTag(image string) string {
	name, digest, _ := strings.Cut(image, "@")

	// A colon before the last slash belongs to the registry port, not to the tag.
	name = name[strings.LastIndex(name, "/")+1:]
	if _, tag, ok := strings.Cut(name, ":"); ok {
		return tag
	}
	if digest != "" {
		return digest
	}
	return "latest"
}

// NewVersionManagerWithDB creates a version manager with an existing DB connection (for testing)
func NewVersionManagerWithDB(appName string, db *database.DB) *VersionManager {
	return &VersionManager{
		appName:          appName,
		db:               db,
		versionGenerator: defaultVersionGenerator,
	}
}

// SetVersionGenerator sets a custom version generator (for testing)
func (vm *VersionManager) SetVersionGenerator(generator VersionGenerator) {
	vm.versionGenerator = generator
}

// DeleteApp removes an application and all its data from the database
func (vm *VersionManager) DeleteApp() error {
	// Start a transaction
	tx, err := vm.db.BeginTx()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback()

	// Get app ID
	var appID int64
	err = tx.QueryRow("SELECT id FROM apps WHERE name = ?", vm.appName).Scan(&appID)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			// App doesn't exist, nothing to delete
			return nil
		}
		return fmt.Errorf("failed to get app ID: %w", err)
	}

	// Delete related records (foreign keys should handle this, but being explicit)
	tables := []string{
		"deployments",
		"domains",
		"metrics",
		"health_checks",
		"alerts",
		"events",
		"monitoring_config",
	}

	for _, table := range tables {
		query := fmt.Sprintf("DELETE FROM %s WHERE app_id = ?", table)
		if _, err := tx.Exec(query, appID); err != nil {
			return fmt.Errorf("failed to delete from %s: %w", table, err)
		}
	}

	// Finally delete the app itself
	if _, err := tx.Exec("DELETE FROM apps WHERE id = ?", appID); err != nil {
		return fmt.Errorf("failed to delete app: %w", err)
	}

	// Commit transaction
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}
