package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Everything an upgrade leaves in the folder of the binary starts with this.
const leftoverPrefix = ".agentbox-upgrade-"

// Install replaces the binary at target with a release. The old one stays in
// place and working until the new one is complete, matches the release's
// checksum and has run once.
func (r Releases) Install(ctx context.Context, version string, target string) error {
	folder := filepath.Dir(target)
	name := assetName(runtime.GOOS, runtime.GOARCH)
	want, err := r.checksum(ctx, version, name)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	// In the same folder, because a rename only replaces a file in one step on
	// the same disk.
	next, err := os.CreateTemp(folder, leftoverPrefix+"*"+filepath.Ext(name))
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("you can't write to %s", folder)
		}
		return err
	}
	defer os.Remove(next.Name())
	defer next.Close()

	hash := sha256.New()
	if err := r.download(ctx, version, name, maxBinary, io.MultiWriter(next, hash)); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf("%s does not match the checksum of release %s (expected %s, got %s)", name, version, want, got)
	}
	if err := next.Chmod(info.Mode().Perm() | 0o100); err != nil {
		return err
	}
	if err := next.Sync(); err != nil {
		return err
	}
	if err := next.Close(); err != nil {
		return err
	}
	if err := runsAs(ctx, next.Name(), version); err != nil {
		return err
	}
	return replace(next.Name(), target)
}

func assetName(system string, processor string) string {
	name := "agentbox_" + system + "_" + processor
	if system == "windows" {
		name += ".exe"
	}
	return name
}

// runsAs starts the new binary once, so one that can't run here never replaces
// one that does.
func runsAs(ctx context.Context, binary string, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "--version").Output()
	if err != nil {
		return fmt.Errorf("agentbox %s does not run on this computer: %w", version, err)
	}
	if got := strings.TrimSpace(string(output)); got != version {
		return fmt.Errorf("the download says it is version %q, not %s", got, version)
	}
	return nil
}

// RemoveLeftovers deletes what earlier upgrades left beside target: the download
// of one that was killed and, on Windows, the version that was replaced while it
// ran. A recent download may belong to an upgrade that is still running.
func RemoveLeftovers(target string) {
	folder := filepath.Dir(target)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), leftoverPrefix) {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() && (isReplaced(entry.Name()) || time.Since(info.ModTime()) > time.Hour) {
			_ = os.Remove(filepath.Join(folder, entry.Name()))
		}
	}
}

// Target returns the file that the running command was started from, past any links.
func Target() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(executable)
}

var (
	folderOwners = map[string]string{
		"node_modules":  "npm",
		"cellar":        "Homebrew",
		"caskroom":      "Homebrew",
		"mise":          "mise",
		"asdf":          "asdf",
		".asdf":         "asdf",
		"aquaproj-aqua": "aqua",
		"scoop":         "Scoop",
		"winget":        "WinGet",
		"chocolatey":    "Chocolatey",
		"snap":          "Snap",
	}
	rootOwners = map[string]string{
		"/nix/store/": "Nix",
		"/gnu/store/": "Guix",
		"/usr/bin/":   "the system's package manager",
		"/usr/sbin/":  "the system's package manager",
		"/usr/lib/":   "the system's package manager",
		"/bin/":       "the system's package manager",
	}
	versionedFolder = regexp.MustCompile(`(^|[-_@v])\d+\.\d+\.\d+$`)
)

// PackageManager names what owns the binary at target, or returns "" when it is
// the user's own file. Replacing a package manager's file would leave its
// records wrong, and its next update would undo the change.
func PackageManager(target string) string {
	location := strings.ToLower(strings.ReplaceAll(target, "\\", "/"))
	for root, owner := range rootOwners {
		if strings.HasPrefix(location, root) {
			return owner
		}
	}
	folders := strings.Split(location, "/")
	folders = folders[:len(folders)-1]
	for _, folder := range folders {
		if owner := folderOwners[folder]; owner != "" {
			return owner
		}
	}
	// Package managers that are not listed keep every version in its own folder.
	for _, folder := range folders {
		if versionedFolder.MatchString(folder) {
			return "a package manager"
		}
	}
	return ""
}
