package database_test

import (
	"database/sql"
	"testing"

	"github.com/shipyard/cli/pkg/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// TestNewDB tests database creation with in-memory SQLite
func TestNewDB(t *testing.T) {
	t.Run("creates in-memory database successfully", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err, "should create database without error")
		require.NotNil(t, db, "database should not be nil")

		defer db.Close()

		assert.NotNil(t, db.GetConnection(), "connection should not be nil")
		assert.Equal(t, ":memory:", db.GetPath(), "path should be :memory: for test db")
	})

	t.Run("initializes schema correctly", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Check if main tables exist
		tables := []string{
			"apps",
			"deployments",
			"domains",
			"registry_credentials",
			"metrics",
			"health_checks",
			"alerts",
			"events",
			"monitoring_config",
		}

		for _, table := range tables {
			var name string
			query := "SELECT name FROM sqlite_master WHERE type='table' AND name=?"
			err := db.GetConnection().QueryRow(query, table).Scan(&name)
			assert.NoError(t, err, "table %s should exist", table)
			assert.Equal(t, table, name, "table name should match")
		}
	})

	t.Run("enables foreign keys", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		var fkEnabled int
		err = db.GetConnection().QueryRow("PRAGMA foreign_keys").Scan(&fkEnabled)
		require.NoError(t, err)
		assert.Equal(t, 1, fkEnabled, "foreign keys should be enabled")
	})
}

// TestGetOrCreateApp tests app creation and retrieval
func TestGetOrCreateApp(t *testing.T) {
	t.Run("creates new app", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		appID, err := db.GetOrCreateApp("test-app")
		require.NoError(t, err, "should create app without error")
		assert.Greater(t, appID, int64(0), "app ID should be positive")

		// Verify app exists in database
		var name string
		err = db.GetConnection().QueryRow("SELECT name FROM apps WHERE id = ?", appID).Scan(&name)
		require.NoError(t, err)
		assert.Equal(t, "test-app", name)
	})

	t.Run("returns existing app ID", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Create app first time
		appID1, err := db.GetOrCreateApp("test-app")
		require.NoError(t, err)

		// Get app second time (should return same ID)
		appID2, err := db.GetOrCreateApp("test-app")
		require.NoError(t, err)

		assert.Equal(t, appID1, appID2, "should return same app ID")

		// Verify only one app exists
		var count int
		err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM apps WHERE name = ?", "test-app").Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 1, count, "should have only one app with that name")
	})

	t.Run("creates multiple different apps", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		apps := []string{"app1", "app2", "app3"}
		ids := make(map[string]int64)

		for _, appName := range apps {
			id, err := db.GetOrCreateApp(appName)
			require.NoError(t, err)
			ids[appName] = id
		}

		// All IDs should be different
		assert.Len(t, ids, 3, "should have 3 different apps")
		assert.NotEqual(t, ids["app1"], ids["app2"])
		assert.NotEqual(t, ids["app2"], ids["app3"])
		assert.NotEqual(t, ids["app1"], ids["app3"])
	})

	t.Run("handles special characters in app name", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		specialNames := []string{
			"app-with-dashes",
			"app_with_underscores",
			"app.with.dots",
			"app123",
		}

		for _, name := range specialNames {
			id, err := db.GetOrCreateApp(name)
			assert.NoError(t, err, "should handle app name: %s", name)
			assert.Greater(t, id, int64(0))
		}
	})
}

// TestClose tests database connection closing
func TestClose(t *testing.T) {
	t.Run("closes database successfully", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)

		err = db.Close()
		assert.NoError(t, err, "should close without error")

		// Verify connection is closed
		err = db.GetConnection().Ping()
		assert.Error(t, err, "ping should fail on closed connection")
	})

	t.Run("handles double close gracefully", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)

		err = db.Close()
		require.NoError(t, err)

		// Second close should not panic
		err = db.Close()
		// SQLite allows multiple closes, no error expected
		assert.NoError(t, err)
	})
}

// TestPing tests database connection health check
func TestPing(t *testing.T) {
	t.Run("pings successfully", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		err = db.Ping()
		assert.NoError(t, err, "should ping successfully")
	})

	t.Run("fails on closed connection", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)

		db.Close()

		err = db.Ping()
		assert.Error(t, err, "should fail to ping closed connection")
	})
}

// TestGetConnection tests connection retrieval
func TestGetConnection(t *testing.T) {
	t.Run("returns valid connection", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		conn := db.GetConnection()
		assert.NotNil(t, conn, "connection should not be nil")

		// Verify we can use the connection
		var result int
		err = conn.QueryRow("SELECT 1").Scan(&result)
		assert.NoError(t, err)
		assert.Equal(t, 1, result)
	})
}

// TestGetPath tests database path retrieval
func TestGetPath(t *testing.T) {
	t.Run("returns correct path", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		path := db.GetPath()
		assert.Equal(t, ":memory:", path, "test db should use :memory:")
	})
}

// TestBeginTx tests transaction creation
func TestBeginTx(t *testing.T) {
	t.Run("creates transaction successfully", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		tx, err := db.BeginTx()
		require.NoError(t, err, "should create transaction")
		require.NotNil(t, tx, "transaction should not be nil")

		// Cleanup
		tx.Rollback()
	})

	t.Run("transaction can commit", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		tx, err := db.BeginTx()
		require.NoError(t, err)

		// Insert app within transaction
		_, err = tx.Exec("INSERT INTO apps (name) VALUES (?)", "tx-test-app")
		require.NoError(t, err)

		err = tx.Commit()
		assert.NoError(t, err, "should commit transaction")

		// Verify app exists after commit
		var name string
		err = db.GetConnection().QueryRow("SELECT name FROM apps WHERE name = ?", "tx-test-app").Scan(&name)
		assert.NoError(t, err)
		assert.Equal(t, "tx-test-app", name)
	})

	t.Run("transaction can rollback", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		tx, err := db.BeginTx()
		require.NoError(t, err)

		// Insert app within transaction
		_, err = tx.Exec("INSERT INTO apps (name) VALUES (?)", "rollback-test-app")
		require.NoError(t, err)

		err = tx.Rollback()
		assert.NoError(t, err, "should rollback transaction")

		// Verify app does NOT exist after rollback
		var count int
		err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM apps WHERE name = ?", "rollback-test-app").Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 0, count, "app should not exist after rollback")
	})
}

// TestForeignKeyConstraints tests foreign key enforcement
func TestForeignKeyConstraints(t *testing.T) {
	t.Run("enforces foreign key on deployments", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Try to insert deployment with invalid app_id
		_, err = db.GetConnection().Exec(`
			INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (999, 'v1', 'nginx:latest', 'latest', 'hash1', '{}', 'hash2', 'success')
		`)

		assert.Error(t, err, "should fail with foreign key constraint")
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("cascades delete from apps to deployments", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Create app
		appID, err := db.GetOrCreateApp("cascade-test")
		require.NoError(t, err)

		// Create deployment
		_, err = db.GetConnection().Exec(`
			INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (?, 'v1', 'nginx:latest', 'latest', 'hash1', '{}', 'hash2', 'success')
		`, appID)
		require.NoError(t, err)

		// Delete app
		_, err = db.GetConnection().Exec("DELETE FROM apps WHERE id = ?", appID)
		require.NoError(t, err)

		// Verify deployment was also deleted
		var count int
		err = db.GetConnection().QueryRow("SELECT COUNT(*) FROM deployments WHERE app_id = ?", appID).Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 0, count, "deployment should be deleted when app is deleted")
	})
}

// TestUniqueConstraints tests unique constraint enforcement
func TestUniqueConstraints(t *testing.T) {
	t.Run("enforces unique app name", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Insert first app
		_, err = db.GetConnection().Exec("INSERT INTO apps (name) VALUES (?)", "unique-test")
		require.NoError(t, err)

		// Try to insert duplicate
		_, err = db.GetConnection().Exec("INSERT INTO apps (name) VALUES (?)", "unique-test")
		assert.Error(t, err, "should fail with unique constraint")
		assert.Contains(t, err.Error(), "UNIQUE constraint failed")
	})

	t.Run("enforces unique deployment version per app", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		appID, err := db.GetOrCreateApp("version-test")
		require.NoError(t, err)

		// Insert first deployment
		_, err = db.GetConnection().Exec(`
			INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (?, 'v1', 'nginx:latest', 'latest', 'hash1', '{}', 'hash2', 'success')
		`, appID)
		require.NoError(t, err)

		// Try to insert duplicate version for same app
		_, err = db.GetConnection().Exec(`
			INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (?, 'v1', 'nginx:alpine', 'alpine', 'hash3', '{}', 'hash4', 'success')
		`, appID)
		assert.Error(t, err, "should fail with unique constraint")
	})
}

// TestViews tests database views
func TestViews(t *testing.T) {
	t.Run("deployment_history view works", func(t *testing.T) {
		db, err := newTestDB(t)
		require.NoError(t, err)
		defer db.Close()

		// Create app and deployment
		appID, err := db.GetOrCreateApp("view-test")
		require.NoError(t, err)

		_, err = db.GetConnection().Exec(`
			INSERT INTO deployments (app_id, version, image, image_tag, image_hash, config_json, config_hash, status)
			VALUES (?, 'v1', 'nginx:latest', 'latest', 'hash1', '{}', 'hash2', 'success')
		`, appID)
		require.NoError(t, err)

		// Query view
		var appName, version string
		err = db.GetConnection().QueryRow("SELECT app_name, version FROM deployment_history WHERE app_name = ?", "view-test").Scan(&appName, &version)
		assert.NoError(t, err)
		assert.Equal(t, "view-test", appName)
		assert.Equal(t, "v1", version)
	})
}

// Helper function to create a test database
func newTestDB(t *testing.T) (*database.DB, error) {
	t.Helper()

	// Create in-memory SQLite database
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}

	// Enable foreign keys
	if _, err := conn.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, err
	}

	// Create a DB instance with direct access to internal fields
	// We'll need to use reflection or expose methods for testing
	// For now, let's create a helper in database package

	// Read and execute schema
	schema, err := database.ReadSchema()
	if err != nil {
		return nil, err
	}

	if _, err := conn.Exec(schema); err != nil {
		return nil, err
	}

	// Create a wrapper that implements the same interface
	return database.NewDBWithConnection(conn, ":memory:")
}

// Benchmark tests
func BenchmarkGetOrCreateApp(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	schema, _ := database.ReadSchema()
	db.Exec(schema)

	testDB, _ := database.NewDBWithConnection(db, ":memory:")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		testDB.GetOrCreateApp("bench-app")
	}
}

func BenchmarkInsertMetrics(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	schema, _ := database.ReadSchema()
	db.Exec(schema)

	testDB, _ := database.NewDBWithConnection(db, ":memory:")
	appID, _ := testDB.GetOrCreateApp("bench-app")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		db.Exec("INSERT INTO metrics (app_id, metric_type, value, unit) VALUES (?, 'cpu', 50.0, 'percent')", appID)
	}
}
