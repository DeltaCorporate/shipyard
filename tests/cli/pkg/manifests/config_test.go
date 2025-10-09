package manifests_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shipyard/cli/pkg/manifests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadConfig tests loading configuration from YAML files
func TestLoadConfig(t *testing.T) {
	t.Run("loads valid minimal config", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-minimal.yaml"))
		require.NoError(t, err)
		require.NotNil(t, config)

		assert.Equal(t, "test-app", config.App.Name)
		assert.Equal(t, "nginx:latest", config.App.Image)
		assert.Equal(t, 80, config.App.Port)
	})

	t.Run("loads valid full config", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-full.yaml"))
		require.NoError(t, err)
		require.NotNil(t, config)

		// App config
		assert.Equal(t, "my-awesome-app", config.App.Name)
		assert.Equal(t, "ghcr.io/user/my-app:v1.2.3", config.App.Image)
		assert.Equal(t, 3000, config.App.Port)
		assert.Equal(t, "production", config.App.Namespace)

		// Resources
		assert.Equal(t, "500m", config.Resources.CPU)
		assert.Equal(t, "512Mi", config.Resources.Memory)

		// Scaling
		assert.Equal(t, 2, config.Scaling.Min)
		assert.Equal(t, 10, config.Scaling.Max)
		assert.Equal(t, 75, config.Scaling.TargetCPU)

		// Health
		assert.Equal(t, "/health", config.Health.Liveness.Path)
		assert.Equal(t, 3000, config.Health.Liveness.Port)
		assert.Equal(t, "/ready", config.Health.Readiness.Path)

		// Env
		assert.Equal(t, "production", config.Env["NODE_ENV"])
		assert.Equal(t, "https://api.example.com", config.Env["API_URL"])

		// Domains
		assert.Len(t, config.Domains, 2)
		assert.Contains(t, config.Domains, "my-app.example.com")
		assert.Contains(t, config.Domains, "api.my-app.example.com")
	})

	t.Run("loads CICD enabled config", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("cicd-enabled.yaml"))
		require.NoError(t, err)

		assert.True(t, config.CICD.Enabled)
		assert.Equal(t, "${IMAGE_TAG}", config.CICD.ImageTag)
	})

	t.Run("applies default values", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-minimal.yaml"))
		require.NoError(t, err)

		// Port should already be set to 80 from fixture, not defaulted
		assert.Equal(t, 80, config.App.Port)

		// Resources defaults
		assert.Equal(t, "100m", config.Resources.CPU)
		assert.Equal(t, "128Mi", config.Resources.Memory)

		// Scaling defaults
		assert.Equal(t, 1, config.Scaling.Min)
		assert.Equal(t, 10, config.Scaling.Max)
		assert.Equal(t, 70, config.Scaling.TargetCPU)
	})

	t.Run("handles file not found", func(t *testing.T) {
		config, err := manifests.LoadConfig("nonexistent.yaml")
		assert.Error(t, err)
		assert.Nil(t, config)
		assert.Contains(t, err.Error(), "failed to read config file")
	})

	t.Run("handles invalid YAML", func(t *testing.T) {
		// Create temp file with invalid YAML
		tmpFile := createTempFile(t, "invalid.yaml", "invalid: yaml: content: [")
		defer os.Remove(tmpFile)

		config, err := manifests.LoadConfig(tmpFile)
		assert.Error(t, err)
		assert.Nil(t, config)
		assert.Contains(t, err.Error(), "failed to parse config file")
	})
}

// TestAppConfig_GetNamespace tests namespace resolution
func TestAppConfig_GetNamespace(t *testing.T) {
	tests := []struct {
		name      string
		appName   string
		namespace string
		want      string
	}{
		{
			name:      "uses explicit namespace",
			appName:   "my-app",
			namespace: "production",
			want:      "production",
		},
		{
			name:      "uses app name when namespace not specified",
			appName:   "my-app",
			namespace: "",
			want:      "my-app",
		},
		{
			name:      "normalizes namespace with underscores",
			appName:   "my-app",
			namespace: "my_namespace",
			want:      "my-namespace",
		},
		{
			name:      "normalizes namespace with uppercase",
			appName:   "my-app",
			namespace: "PRODUCTION",
			want:      "production",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := manifests.AppConfig{
				Name:      tt.appName,
				Namespace: tt.namespace,
			}
			got := app.GetNamespace()
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestAppConfig_GetDNSName tests DNS name normalization
func TestAppConfig_GetDNSName(t *testing.T) {
	tests := []struct {
		name    string
		appName string
		want    string
	}{
		{
			name:    "simple lowercase name",
			appName: "myapp",
			want:    "myapp",
		},
		{
			name:    "converts uppercase to lowercase",
			appName: "MyApp",
			want:    "myapp",
		},
		{
			name:    "replaces underscores with hyphens",
			appName: "my_app",
			want:    "my-app",
		},
		{
			name:    "removes invalid characters",
			appName: "my@app!",
			want:    "myapp",
		},
		{
			name:    "handles numbers",
			appName: "app123",
			want:    "app123",
		},
		{
			name:    "prefixes if starts with number",
			appName: "123app",
			want:    "app-123app",
		},
		{
			name:    "trims leading/trailing hyphens",
			appName: "-my-app-",
			want:    "my-app",
		},
		{
			name:    "handles empty after cleaning",
			appName: "@@@",
			want:    "my-app",
		},
		{
			name:    "complex name with mixed issues",
			appName: "My_App_123!",
			want:    "my-app-123",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := manifests.AppConfig{Name: tt.appName}
			got := app.GetDNSName()
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestConfigStructures tests configuration struct initialization
func TestConfigStructures(t *testing.T) {
	t.Run("empty config initializes correctly", func(t *testing.T) {
		config := &manifests.Config{}
		assert.NotNil(t, config)
		assert.Empty(t, config.App.Name)
		assert.Empty(t, config.Env)
		assert.Empty(t, config.Domains)
	})

	t.Run("nested structures initialize", func(t *testing.T) {
		config := &manifests.Config{
			App: manifests.AppConfig{
				Name:  "test",
				Image: "nginx:latest",
				Port:  80,
			},
			Health: manifests.HealthConfig{
				Liveness: manifests.ProbeConfig{
					Path: "/health",
					Port: 80,
				},
			},
		}

		assert.Equal(t, "test", config.App.Name)
		assert.Equal(t, "/health", config.Health.Liveness.Path)
	})
}

// TestConfigEnvVars tests environment variables
func TestConfigEnvVars(t *testing.T) {
	t.Run("parses environment variables", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-full.yaml"))
		require.NoError(t, err)

		assert.Len(t, config.Env, 3)
		assert.Equal(t, "production", config.Env["NODE_ENV"])
		assert.Equal(t, "https://api.example.com", config.Env["API_URL"])
		assert.Equal(t, "postgres.default.svc.cluster.local", config.Env["DATABASE_HOST"])
	})

	t.Run("handles empty env", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-minimal.yaml"))
		require.NoError(t, err)

		assert.Empty(t, config.Env)
	})
}

// TestServiceConfig tests service configuration
func TestServiceConfig(t *testing.T) {
	t.Run("defaults to ClusterIP", func(t *testing.T) {
		config := &manifests.Config{
			Service: manifests.ServiceConfig{},
		}

		assert.Empty(t, config.Service.Type)
		// Type will be set during manifest generation, not during config loading
	})

	t.Run("parses service type", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-full.yaml"))
		require.NoError(t, err)

		assert.Equal(t, "ClusterIP", config.Service.Type)
	})
}

// TestScalingConfig tests scaling configuration
func TestScalingConfig(t *testing.T) {
	t.Run("applies scaling defaults", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-minimal.yaml"))
		require.NoError(t, err)

		assert.Equal(t, 1, config.Scaling.Min)
		assert.Equal(t, 10, config.Scaling.Max)
		assert.Equal(t, 70, config.Scaling.TargetCPU)
	})

	t.Run("respects custom scaling values", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-full.yaml"))
		require.NoError(t, err)

		assert.Equal(t, 2, config.Scaling.Min)
		assert.Equal(t, 10, config.Scaling.Max)
		assert.Equal(t, 75, config.Scaling.TargetCPU)
	})
}

// TestDomains tests domain configuration
func TestDomains(t *testing.T) {
	t.Run("parses multiple domains", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-full.yaml"))
		require.NoError(t, err)

		assert.Len(t, config.Domains, 2)
		assert.Equal(t, "my-app.example.com", config.Domains[0])
		assert.Equal(t, "api.my-app.example.com", config.Domains[1])
	})

	t.Run("handles no domains", func(t *testing.T) {
		config, err := manifests.LoadConfig(fixtureFile("valid-minimal.yaml"))
		require.NoError(t, err)

		assert.Empty(t, config.Domains)
	})
}

// Helper functions

func fixtureFile(name string) string {
	return filepath.Join("fixtures", name)
}

func createTempFile(t *testing.T, name, content string) string {
	t.Helper()

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, name)

	err := os.WriteFile(tmpFile, []byte(content), 0644)
	require.NoError(t, err)

	return tmpFile
}
