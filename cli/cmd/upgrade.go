package cmd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	versionpkg "github.com/shipyard/cli/pkg/version"
	"github.com/spf13/cobra"
)

var (
	forceUpgrade bool
	skipConfirm  bool
)

var upgradeCmd = &cobra.Command{
	Use:   "upgrade",
	Short: "Upgrade Shipyard CLI to the latest version",
	Long: `Upgrade Shipyard CLI to the latest version from GitHub releases.

This command will:
- Download the latest version for your platform
- Check it against the checksums of the release, and run it once
- Replace the current binary

Examples:
  shipyard upgrade              # Upgrade with confirmation
  shipyard upgrade --yes        # Skip confirmation prompt
  shipyard upgrade --force      # Install again, even if it is the current version`,
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true, // main prints them
	RunE: func(cmd *cobra.Command, args []string) error {
		executable, err := os.Executable()
		if err == nil {
			executable, err = filepath.EvalSymlinks(executable)
		}
		if err != nil {
			return fmt.Errorf("failed to find the current binary: %w", err)
		}
		return runUpgrade(versionpkg.ReleasesURL, executable)
	},
}

func init() {
	rootCmd.AddCommand(upgradeCmd)
	upgradeCmd.Flags().BoolVar(&forceUpgrade, "force", false, "Install without confirmation, even if it is the current version")
	upgradeCmd.Flags().BoolVar(&skipConfirm, "yes", false, "Skip confirmation prompt")
}

func runUpgrade(releasesURL, executable string) error {
	fmt.Printf("📋 Current version: %s\n", cliVersion)
	latest, err := versionpkg.Latest(releasesURL)
	if err != nil {
		return fmt.Errorf("failed to check the latest version: %w", err)
	}
	fmt.Printf("📦 Latest version: %s\n", latest)
	if !forceUpgrade && cliVersion == latest {
		fmt.Println("✅ You already have the latest version!")
		return nil
	}
	if !skipConfirm && !forceUpgrade && !confirmUpgrade(cliVersion, latest) {
		fmt.Println("❌ Upgrade cancelled")
		return nil
	}

	asset := assetName(runtime.GOOS, runtime.GOARCH)
	url := releasesURL + "/download/" + latest + "/"
	fmt.Printf("📥 Downloading %s\n", url+asset)
	checksums, err := download(url + "checksums.txt")
	if err != nil {
		return err
	}
	binary, err := download(url + asset)
	if err != nil {
		return err
	}
	if err := verifyChecksum(binary, checksums, asset); err != nil {
		return err
	}
	if err := replaceExecutable(binary, executable); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("%w\nYou cannot write in %s: run \"sudo shipyard upgrade\"", err, filepath.Dir(executable))
		}
		return err
	}
	fmt.Printf("✅ Shipyard CLI is now %s\n", latest)
	return nil
}

// assetName is the name of the binary in a release.
func assetName(goos, goarch string) string {
	name := "shipyard-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", url, err)
	}
	return data, nil
}

// verifyChecksum reads the lines of sha256sum: "<checksum>  <path>".
func verifyChecksum(binary, checksums []byte, asset string) error {
	sum := sha256.Sum256(binary)
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || path.Base(strings.TrimPrefix(fields[1], "*")) != asset {
			continue
		}
		if fields[0] != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("the checksum of %s is wrong: the download is damaged, nothing was changed", asset)
		}
		return nil
	}
	return fmt.Errorf("the release has no checksum for %s, nothing was changed", asset)
}

// replaceExecutable puts the new binary in place in one step. Writing into the current one is
// not possible: Linux refuses it while it runs, and macOS then kills the program.
func replaceExecutable(binary []byte, target string) error {
	// Windows only runs files that end with .exe
	temp, err := os.CreateTemp(filepath.Dir(target), ".shipyard-upgrade-*"+filepath.Ext(target))
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = io.Copy(temp, bytes.NewReader(binary))
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(temp.Name(), 0755); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, temp.Name(), "--version").CombinedOutput(); err != nil {
		return fmt.Errorf("the new version does not start, nothing was changed: %w\n%s", err, out)
	}

	if runtime.GOOS != "windows" {
		return os.Rename(temp.Name(), target)
	}
	// Windows can rename a program that runs, but neither replace nor delete it
	old := target + ".old"
	os.Remove(old) // left by the previous upgrade
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return errors.Join(err, os.Rename(old, target))
	}
	return nil
}

func confirmUpgrade(current, latest string) bool {
	fmt.Printf("⚠️  Upgrade Shipyard CLI from %s to %s?\n", current, latest)
	fmt.Print("Continue? [y/N]: ")

	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	response = strings.TrimSpace(strings.ToLower(response))

	return response == "y" || response == "yes"
}
