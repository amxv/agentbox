package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"agentbox/internal/agentbox/profiles"
	"agentbox/internal/agentbox/selfupdate"
	"agentbox/internal/agentbox/version"
)

const upgradeUsage = "Usage: agentbox upgrade [--check] [--json]"

type upgradeResult struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	Upgraded        bool   `json:"upgraded"`
	Path            string `json:"path"`
}

func (r *Runner) runUpgrade(args []string) error {
	fs := newFlagSet("upgrade")
	checkOnly := fs.Bool("check", false, "look for a newer version without installing it")
	jsonOut := fs.Bool("json", false, "print raw JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New(upgradeUsage)
	}
	if version.ReleasesURL == "" {
		return fmt.Errorf("This agentbox was built from source, so it has no release to upgrade from. To install a release, run:\n  %s", installCommand())
	}
	target, err := selfupdate.Target()
	if err != nil {
		return err
	}
	owner := selfupdate.PackageManager(target)
	if owner != "" && !*checkOnly {
		return errors.New(managedInstallMessage(target, owner))
	}
	if !*checkOnly {
		selfupdate.RemoveLeftovers(target)
	}

	// An interrupted upgrade cleans up after itself.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	releases := selfupdate.Releases{URL: version.ReleasesURL, Client: r.HTTPClient}
	latest, err := releases.Latest(ctx)
	if err != nil {
		return fmt.Errorf("Could not look for a newer version: %w", err)
	}
	result := upgradeResult{Current: version.Version, Latest: latest, UpdateAvailable: selfupdate.Newer(latest, version.Version), Path: target}
	if result.UpdateAvailable && !*checkOnly {
		if !*jsonOut {
			fmt.Fprintf(r.Stdout, "Downloading agentbox %s...\n", latest)
		}
		if err := releases.Install(ctx, latest, target); err != nil {
			return fmt.Errorf("Could not upgrade: %w.\nNothing was changed. You still have agentbox %s.", err, version.Version)
		}
		result.Upgraded = true
	}
	if *jsonOut {
		return printJSON(r.Stdout, result)
	}
	switch {
	case result.Upgraded:
		fmt.Fprintf(r.Stdout, "Upgraded agentbox from %s to %s at %s.\n", result.Current, latest, target)
	case result.UpdateAvailable:
		fmt.Fprintln(r.Stdout, updateNotice(latest, owner))
	case latest == result.Current:
		fmt.Fprintf(r.Stdout, "agentbox %s is the latest version.\n", latest)
	default:
		fmt.Fprintf(r.Stdout, "You have agentbox %s, which is newer than the latest release, %s.\n", result.Current, latest)
	}
	return nil
}

// afterCommand runs the daily check. It comes after the command's own work and
// output, and it never prints to stdout.
func (r *Runner) afterCommand(args []string, succeeded bool) {
	if version.ReleasesURL == "" || r.command == "" || r.command == "upgrade" || selfupdate.DailyDisabled() {
		return
	}
	daily := selfupdate.Daily{Folder: profiles.DefaultConfigDir()}
	if succeeded && !asksForJSON(args) {
		if latest := daily.Tell(version.Version); latest != "" {
			owner := ""
			if target, err := selfupdate.Target(); err == nil {
				owner = selfupdate.PackageManager(target)
			}
			fmt.Fprintf(r.Stderr, "\n%s\n", updateNotice(latest, owner))
		}
	}
	daily.StartCheck()
}

// checkForRelease is the background process that afterCommand starts.
func checkForRelease() {
	if version.ReleasesURL == "" {
		return
	}
	if target, err := selfupdate.Target(); err == nil && selfupdate.PackageManager(target) == "" {
		selfupdate.RemoveLeftovers(target)
	}
	selfupdate.Daily{Folder: profiles.DefaultConfigDir()}.Check(selfupdate.Releases{URL: version.ReleasesURL})
}

func asksForJSON(args []string) bool {
	for _, arg := range args {
		if name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "="); name == "json" && strings.HasPrefix(arg, "-") {
			return true
		}
	}
	return false
}

func updateNotice(latest string, owner string) string {
	notice := fmt.Sprintf("agentbox %s is available. This is %s. ", latest, version.Version)
	if owner != "" {
		return notice + fmt.Sprintf("It was installed with %s, so upgrade it there.", owner)
	}
	return notice + "To upgrade, run: agentbox upgrade"
}

func managedInstallMessage(target string, owner string) string {
	if owner == "npm" {
		return fmt.Sprintf(`Nothing was changed. This agentbox was installed with npm, which no longer gets new versions:
  %s

To move to the new install, remove the npm one and run the installer. Your saved profiles stay.
  npm uninstall -g @amxv/agentbox
  %s`, target, installCommand())
	}
	return fmt.Sprintf("Nothing was changed. This agentbox belongs to %s, so upgrade it there:\n  %s", owner, target)
}

func installCommand() string {
	if runtime.GOOS == "windows" {
		return "irm " + version.Site + "/install.ps1 | iex"
	}
	return "curl -fsSL " + version.Site + "/install.sh | sh"
}
