package version

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"
)

// Current holds the current version (set by main)
var Current = "dev"

// CheckInfo holds version check information
type CheckInfo struct {
	LastCheck      time.Time `json:"last_check"`
	LatestVersion  string    `json:"latest_version"`
	CurrentVersion string    `json:"current_version"`
	Notified       bool      `json:"notified"`
}

// NotifyIfUpdateAvailable checks for updates and shows notification if needed
func NotifyIfUpdateAvailable(currentVersion string) {
	// Only check once per day maximum
	if !shouldCheckForUpdate() {
		return
	}

	latestVersion, err := Latest(ReleasesURL)
	if err != nil {
		// Silently fail for version checks
		return
	}

	// Update check info
	updateCheckInfo(currentVersion, latestVersion)

	// Show notification if update available and not already notified today
	if latestVersion != currentVersion && !wasNotifiedToday(currentVersion, latestVersion) {
		showUpdateNotification(currentVersion, latestVersion)
		markAsNotified(currentVersion, latestVersion)
	}
}

// shouldCheckForUpdate determines if we should check for updates
func shouldCheckForUpdate() bool {
	checkFile := getCheckFilePath()

	info, err := os.Stat(checkFile)
	if err != nil {
		// File doesn't exist, should check
		return true
	}

	// Check if more than 24 hours have passed
	return time.Since(info.ModTime()) > 24*time.Hour
}

// ReleasesURL is where the versions of Shipyard are published
const ReleasesURL = "https://github.com/DeltaCorporate/shipyard/releases"

// Latest returns the latest version. It follows the "latest" link to the page of that version:
// the GitHub API allows only a few requests per hour.
func Latest(releasesURL string) (string, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(releasesURL + "/latest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	page := resp.Request.URL.Path
	if resp.StatusCode != http.StatusOK || path.Base(path.Dir(page)) != "tag" {
		return "", fmt.Errorf("no version found at %s/latest: %s", releasesURL, resp.Status)
	}
	return path.Base(page), nil
}

// getCheckFilePath returns the path to the version check file
func getCheckFilePath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/shipyard-version-check"
	}

	shipyardDir := filepath.Join(homeDir, ".shipyard")
	os.MkdirAll(shipyardDir, 0700)

	return filepath.Join(shipyardDir, "version-check.json")
}

// updateCheckInfo updates the version check information
func updateCheckInfo(currentVersion, latestVersion string) {
	checkFile := getCheckFilePath()

	info := CheckInfo{
		LastCheck:      time.Now(),
		LatestVersion:  latestVersion,
		CurrentVersion: currentVersion,
		Notified:       false,
	}

	// Try to read existing info to preserve notification status
	if data, err := os.ReadFile(checkFile); err == nil {
		var existingInfo CheckInfo
		if json.Unmarshal(data, &existingInfo) == nil {
			// Preserve notification status if versions haven't changed
			if existingInfo.CurrentVersion == currentVersion && existingInfo.LatestVersion == latestVersion {
				info.Notified = existingInfo.Notified
			}
		}
	}

	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return
	}

	os.WriteFile(checkFile, data, 0644)
}

// wasNotifiedToday checks if user was already notified about this version today
func wasNotifiedToday(currentVersion, latestVersion string) bool {
	checkFile := getCheckFilePath()

	data, err := os.ReadFile(checkFile)
	if err != nil {
		return false
	}

	var info CheckInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return false
	}

	// Check if we already notified about this specific version combination today
	return info.Notified &&
		info.CurrentVersion == currentVersion &&
		info.LatestVersion == latestVersion &&
		time.Since(info.LastCheck) < 24*time.Hour
}

// markAsNotified marks that the user has been notified about the available update
func markAsNotified(currentVersion, latestVersion string) {
	checkFile := getCheckFilePath()

	info := CheckInfo{
		LastCheck:      time.Now(),
		LatestVersion:  latestVersion,
		CurrentVersion: currentVersion,
		Notified:       true,
	}

	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return
	}

	os.WriteFile(checkFile, data, 0644)
}

// showUpdateNotification displays the update notification
func showUpdateNotification(currentVersion, latestVersion string) {
	fmt.Printf("\n🎉 \033[32mNew Shipyard version available!\033[0m\n")
	fmt.Printf("   Current: %s → Latest: \033[32m%s\033[0m\n", currentVersion, latestVersion)
	fmt.Printf("   Run \033[36mshipyard upgrade\033[0m to update\n")
	fmt.Printf("   Or: \033[36mcurl -sSL %s/latest/download/install.sh | INSTALL_K3S=false bash\033[0m\n\n", ReleasesURL)
}
