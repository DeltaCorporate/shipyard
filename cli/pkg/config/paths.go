package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

var warnOnce sync.Once

// Protect removes the rights of other accounts on a file or a directory. It only warns when this
// is not possible, for example on a volume that belongs to another account.
func Protect(path string, mode os.FileMode) {
	info, err := os.Stat(path)
	if err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&^mode != 0 {
		err = os.Chmod(path, mode)
	}
	if err != nil {
		warnOnce.Do(func() { fmt.Fprintf(os.Stderr, "⚠️  Other accounts of this machine may read %s: %v\n", path, err) })
	}
}

// GetShipyardDir returns the global Shipyard directory (~/.shipyard)
func GetShipyardDir() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	shipyardDir := filepath.Join(homeDir, ".shipyard")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(shipyardDir, 0700); err != nil {
		return "", err
	}

	Protect(shipyardDir, 0700) // older versions let every account of the machine read it

	return shipyardDir, nil
}

// GetManifestsDir returns the manifests directory (~/.shipyard/manifests)
func GetManifestsDir() (string, error) {
	shipyardDir, err := GetShipyardDir()
	if err != nil {
		return "", err
	}

	manifestsDir := filepath.Join(shipyardDir, "manifests")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(manifestsDir, 0700); err != nil {
		return "", err
	}

	return manifestsDir, nil
}

// GetDatabasePath returns the database file path (~/.shipyard/manifests/shipyard.db)
func GetDatabasePath() (string, error) {
	manifestsDir, err := GetManifestsDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(manifestsDir, "shipyard.db"), nil
}

// GetAppsDir returns the apps manifests directory (~/.shipyard/manifests/apps)
func GetAppsDir() (string, error) {
	manifestsDir, err := GetManifestsDir()
	if err != nil {
		return "", err
	}

	appsDir := filepath.Join(manifestsDir, "apps")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(appsDir, 0700); err != nil {
		return "", err
	}

	return appsDir, nil
}

// GetSharedDir returns the shared manifests directory (~/.shipyard/manifests/shared)
func GetSharedDir() (string, error) {
	manifestsDir, err := GetManifestsDir()
	if err != nil {
		return "", err
	}

	sharedDir := filepath.Join(manifestsDir, "shared")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(sharedDir, 0700); err != nil {
		return "", err
	}

	return sharedDir, nil
}
