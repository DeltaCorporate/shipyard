package manifests_test

import (
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
	"github.com/shipyard/cli/pkg/manifests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// versionCounter is used to generate unique versions in tests
var versionCounter int64

// TestGenerateVersion tests version generation
func TestGenerateVersion(t *testing.T) {
	t.Run("generates version with timestamp", func(t *testing.T) {
		vm := newTestVersionManager(t, "test-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{
				Name:  "test-app",
				Image: "nginx:1.21",
			},
		}

		version, err := vm.GenerateVersion(config)
		require.NoError(t, err)
		require.NotNil(t, version)

		// Version should start with 'v' and contain timestamp
		assert.Contains(t, version.Version, "v")
		assert.NotEmpty(t, version.Version)

		// Image details should be extracted
		assert.Equal(t, "nginx:1.21", version.Image)
		assert.Equal(t, "1.21", version.ImageTag)

		// Hashes should be generated
		assert.NotEmpty(t, version.ImageHash)
		assert.NotEmpty(t, version.ConfigHash)

		// Config should be stored
		assert.Equal(t, config, version.Config)

		// Status should be pending
		assert.Equal(t, "pending", version.Status)

		// Timestamp should be recent
		assert.WithinDuration(t, time.Now(), version.Timestamp, 5*time.Second)
	})

	t.Run("extracts image tag correctly", func(t *testing.T) {
		vm := newTestVersionManager(t, "test-app")
		defer vm.Close()

		tests := []struct {
			name     string
			image    string
			wantTag  string
		}{
			{"with tag", "nginx:latest", "latest"},
			{"without tag", "nginx", "latest"},
			{"with registry", "gcr.io/project/app:v1.0.0", "v1.0.0"},
			{"complex tag", "registry.com:5000/app:2.3.4-alpha", "2.3.4-alpha"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				config := &manifests.Config{
					App: manifests.AppConfig{
						Name:  "test-app",
						Image: tt.image,
					},
				}

				version, err := vm.GenerateVersion(config)
				require.NoError(t, err)
				assert.Equal(t, tt.wantTag, version.ImageTag)
			})
		}
	})

	t.Run("generates unique hashes for different configs", func(t *testing.T) {
		vm := newTestVersionManager(t, "test-app")
		defer vm.Close()

		config1 := &manifests.Config{
			App: manifests.AppConfig{Name: "app1", Image: "nginx:1.21"},
		}
		config2 := &manifests.Config{
			App: manifests.AppConfig{Name: "app2", Image: "nginx:1.22"},
		}

		version1, _ := vm.GenerateVersion(config1)
		version2, _ := vm.GenerateVersion(config2)

		assert.NotEqual(t, version1.ImageHash, version2.ImageHash)
		assert.NotEqual(t, version1.ConfigHash, version2.ConfigHash)
	})
}

// TestSaveVersion tests saving versions to database
func TestSaveVersion(t *testing.T) {
	t.Run("saves version successfully", func(t *testing.T) {
		vm := newTestVersionManager(t, "save-test-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{
				Name:  "save-test-app",
				Image: "nginx:latest",
				Port:  80,
			},
		}

		version, err := vm.GenerateVersion(config)
		require.NoError(t, err)

		err = vm.SaveVersion(version)
		require.NoError(t, err)

		// Version should have an ID now
		assert.Greater(t, version.ID, int64(0))
	})

	t.Run("saves multiple versions for same app", func(t *testing.T) {
		vm := newTestVersionManager(t, "multi-version-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "multi-version-app", Image: "nginx:1.0"},
		}

		// Save first version
		v1, _ := vm.GenerateVersion(config)
		err := vm.SaveVersion(v1)
		require.NoError(t, err)

		// Save second version (wait 1 second for different Unix timestamp)
		v2, _ := vm.GenerateVersion(config)
		err = vm.SaveVersion(v2)
		require.NoError(t, err)

		// Both should have different IDs and versions
		assert.NotEqual(t, v1.ID, v2.ID)
		assert.NotEqual(t, v1.Version, v2.Version)
	})
}

// TestLoadVersionHistory tests loading deployment history
func TestLoadVersionHistory(t *testing.T) {
	t.Run("loads version history", func(t *testing.T) {
		vm := newTestVersionManager(t, "history-app")
		defer vm.Close()

		// Create and save 3 versions
		for i := 0; i < 3; i++ {
			config := &manifests.Config{
				App: manifests.AppConfig{Name: "history-app", Image: "nginx:1.0"},
			}
			version, _ := vm.GenerateVersion(config)
			vm.SaveVersion(version)
		}

		// Load history
		history, err := vm.LoadVersionHistory()
		require.NoError(t, err)
		assert.Len(t, history, 3)

		// Should be ordered by deployed_at DESC (newest first)
		assert.True(t, history[0].Timestamp.After(history[1].Timestamp))
		assert.True(t, history[1].Timestamp.After(history[2].Timestamp))
	})

	t.Run("returns empty for app with no versions", func(t *testing.T) {
		vm := newTestVersionManager(t, "no-history-app")
		defer vm.Close()

		history, err := vm.LoadVersionHistory()
		require.NoError(t, err)
		assert.Empty(t, history)
	})
}

// TestUpdateVersionStatus tests status updates
func TestUpdateVersionStatus(t *testing.T) {
	t.Run("updates version status to success", func(t *testing.T) {
		vm := newTestVersionManager(t, "status-app")
		defer vm.Close()

		// Create and save version
		config := &manifests.Config{
			App: manifests.AppConfig{Name: "status-app", Image: "nginx:1.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		// Update status
		err := vm.UpdateVersionStatus(version.Version, "success")
		require.NoError(t, err)

		// Verify status was updated
		history, _ := vm.LoadVersionHistory()
		require.Len(t, history, 1)
		assert.Equal(t, "success", history[0].Status)
		assert.NotNil(t, history[0].CompletedAt)
	})

	t.Run("updates version status to failed", func(t *testing.T) {
		vm := newTestVersionManager(t, "failed-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "failed-app", Image: "nginx:1.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		err := vm.UpdateVersionStatus(version.Version, "failed")
		require.NoError(t, err)

		history, _ := vm.LoadVersionHistory()
		assert.Equal(t, "failed", history[0].Status)
	})

	t.Run("returns error for non-existent version", func(t *testing.T) {
		vm := newTestVersionManager(t, "error-app")
		defer vm.Close()

		err := vm.UpdateVersionStatus("v99999999", "success")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})
}

// TestUpdateVersionError tests error message updates
func TestUpdateVersionError(t *testing.T) {
	t.Run("updates error message", func(t *testing.T) {
		vm := newTestVersionManager(t, "error-msg-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "error-msg-app", Image: "nginx:1.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		errorMsg := "deployment failed: timeout"
		err := vm.UpdateVersionError(version.Version, errorMsg)
		require.NoError(t, err)

		history, _ := vm.LoadVersionHistory()
		assert.Equal(t, "failed", history[0].Status)
		assert.Equal(t, errorMsg, history[0].ErrorMessage)
	})
}

// TestGetLatestSuccessfulVersion tests getting latest successful deployment
func TestGetLatestSuccessfulVersion(t *testing.T) {
	t.Run("returns latest successful version", func(t *testing.T) {
		vm := newTestVersionManager(t, "latest-app")
		defer vm.Close()

		// Create multiple versions with different statuses
		config := &manifests.Config{
			App: manifests.AppConfig{Name: "latest-app", Image: "nginx:1.0"},
		}

		// v1 - success
		v1, _ := vm.GenerateVersion(config)
		vm.SaveVersion(v1)
		vm.UpdateVersionStatus(v1.Version, "success")

		// v2 - failed
		v2, _ := vm.GenerateVersion(config)
		vm.SaveVersion(v2)
		vm.UpdateVersionStatus(v2.Version, "failed")

		// v3 - success (latest)
		v3, _ := vm.GenerateVersion(config)
		vm.SaveVersion(v3)
		vm.UpdateVersionStatus(v3.Version, "success")

		latest, err := vm.GetLatestSuccessfulVersion()
		require.NoError(t, err)
		assert.Equal(t, v3.Version, latest.Version)
		assert.Equal(t, "success", latest.Status)
	})

	t.Run("returns error when no successful version", func(t *testing.T) {
		vm := newTestVersionManager(t, "no-success-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "no-success-app", Image: "nginx:1.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)
		vm.UpdateVersionStatus(version.Version, "failed")

		_, err := vm.GetLatestSuccessfulVersion()
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "no successful deployment found")
	})
}

// TestGetVersionByIdentifier tests getting version by version string or tag
func TestGetVersionByIdentifier(t *testing.T) {
	t.Run("gets version by version string", func(t *testing.T) {
		vm := newTestVersionManager(t, "identifier-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "identifier-app", Image: "nginx:1.21"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		found, err := vm.GetVersionByIdentifier(version.Version)
		require.NoError(t, err)
		assert.Equal(t, version.Version, found.Version)
		assert.Equal(t, version.ImageTag, found.ImageTag)
	})

	t.Run("gets version by image tag", func(t *testing.T) {
		vm := newTestVersionManager(t, "tag-app")
		defer vm.Close()

		config := &manifests.Config{
			App: manifests.AppConfig{Name: "tag-app", Image: "nginx:v2.0.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		found, err := vm.GetVersionByIdentifier("v2.0.0")
		require.NoError(t, err)
		assert.Equal(t, version.Version, found.Version)
		assert.Equal(t, "v2.0.0", found.ImageTag)
	})

	t.Run("returns error for non-existent identifier", func(t *testing.T) {
		vm := newTestVersionManager(t, "notfound-app")
		defer vm.Close()

		_, err := vm.GetVersionByIdentifier("nonexistent")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})
}

// TestListVersions tests listing versions with limit
func TestListVersions(t *testing.T) {
	t.Run("lists all versions", func(t *testing.T) {
		vm := newTestVersionManager(t, "list-app")
		defer vm.Close()

		// Create 5 versions
		for i := 0; i < 5; i++ {
			config := &manifests.Config{
				App: manifests.AppConfig{Name: "list-app", Image: "nginx:1.0"},
			}
			version, _ := vm.GenerateVersion(config)
			vm.SaveVersion(version)
		}

		versions, err := vm.ListVersions(0) // 0 = no limit
		require.NoError(t, err)
		assert.Len(t, versions, 5)
	})

	t.Run("respects limit", func(t *testing.T) {
		vm := newTestVersionManager(t, "limit-app")
		defer vm.Close()

		// Create 10 versions
		for i := 0; i < 10; i++ {
			config := &manifests.Config{
				App: manifests.AppConfig{Name: "limit-app", Image: "nginx:1.0"},
			}
			version, _ := vm.GenerateVersion(config)
			vm.SaveVersion(version)
		}

		versions, err := vm.ListVersions(3)
		require.NoError(t, err)
		assert.Len(t, versions, 3)

		// Should be newest 3
		assert.True(t, versions[0].Timestamp.After(versions[1].Timestamp))
	})
}

// TestDeleteApp tests app deletion
func TestDeleteApp(t *testing.T) {
	t.Run("deletes app and all versions", func(t *testing.T) {
		vm := newTestVersionManager(t, "delete-app")
		defer vm.Close()

		// Create versions
		config := &manifests.Config{
			App: manifests.AppConfig{Name: "delete-app", Image: "nginx:1.0"},
		}
		version, _ := vm.GenerateVersion(config)
		vm.SaveVersion(version)

		// Verify version exists
		history, _ := vm.LoadVersionHistory()
		assert.Len(t, history, 1)

		// Delete app
		err := vm.DeleteApp()
		require.NoError(t, err)

		// Verify versions are gone
		history, _ = vm.LoadVersionHistory()
		assert.Empty(t, history)
	})

	t.Run("handles non-existent app", func(t *testing.T) {
		vm := newTestVersionManager(t, "never-existed-app")
		defer vm.Close()

		// Should not error
		err := vm.DeleteApp()
		assert.NoError(t, err)
	})
}

// Helper functions

// testVersionGenerator creates a fast version generator for tests
func testVersionGenerator() manifests.VersionGenerator {
	return func() string {
		counter := atomic.AddInt64(&versionCounter, 1)
		return fmt.Sprintf("v%d", counter)
	}
}

func newTestVersionManager(t *testing.T, appName string) *manifests.VersionManager {
	t.Helper()

	// Create in-memory database
	conn, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)

	// Enable foreign keys
	_, err = conn.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	// Initialize schema
	schema, err := database.ReadSchema()
	require.NoError(t, err)
	_, err = conn.Exec(schema)
	require.NoError(t, err)

	// Create DB wrapper
	db, err := database.NewDBWithConnection(conn, ":memory:")
	require.NoError(t, err)

	// Create VersionManager manually to use test DB
	vm := manifests.NewVersionManagerWithDB(appName, db)

	// Use fast version generator for tests
	vm.SetVersionGenerator(testVersionGenerator())

	return vm
}
