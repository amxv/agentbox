//go:build !windows

package distribution

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func defaultFolder(home string) string { return filepath.Join(home, ".local", "bin") }

func installCommand(site string) *exec.Cmd {
	return exec.Command("sh", "-c", "curl -fsSL "+site+"/install.sh | sh")
}

func (c *computer) link(to string, at string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		c.t.Fatal(err)
	}
}

func TestStoppedUpgradeCleansUp(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest, releases.stall = newVersion, "/"+asset() })
	for _, attempt := range []*exec.Cmd{exec.Command(c.agentbox(), "upgrade"), installCommand(releases.site)} {
		attempt.Env = c.env
		attempt.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := attempt.Start(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the download to start", func() bool {
			upgrade, _ := filepath.Glob(filepath.Join(c.folder, ".agentbox-upgrade-*"))
			install, _ := filepath.Glob(filepath.Join(c.folder, ".agentbox-install.*", "agentbox"))
			files := append(upgrade, install...)
			return len(files) == 1 && fileSize(files[0]) > 0
		})
		// As Ctrl-C does.
		if err := syscall.Kill(-attempt.Process.Pid, syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		if err := attempt.Wait(); err == nil {
			t.Fatal("a stopped attempt succeeded")
		}
		c.expectVersion(oldVersion)
		c.expectOnlyBinary()
	}
}

// npm deletes whatever is at its link when it removes a package, so our command
// must not take that place.
func TestInstallerWaitsForTheNpmVersionToGo(t *testing.T) {
	for file, removal := range map[string]string{
		".local/lib/node_modules/@amxv/agentbox/bin/agentbox.js": "npm uninstall -g @amxv/agentbox",
		".vite-plus/bin/agentbox":                                "vp remove -g @amxv/agentbox",
	} {
		c := newComputer(t)
		owned := filepath.Join(c.home, filepath.FromSlash(file))
		c.write(owned, []byte("the npm version"), 0o755)
		relative, err := filepath.Rel(c.folder, owned)
		if err != nil {
			t.Fatal(err)
		}
		c.link(relative, c.agentbox())
		if got := c.install(); got.code == 0 || !strings.Contains(got.stderr, removal) || !strings.Contains(got.stderr, "Nothing was changed") {
			t.Fatalf("%s: %+v", file, got)
		}
		if string(c.read(c.agentbox())) != "the npm version" {
			t.Fatalf("%s was changed", file)
		}
		// Removed, but the link may stay.
		if err := os.Remove(owned); err != nil {
			t.Fatal(err)
		}
		c.mustInstall()
		c.expectVersion(oldVersion)
		c.expectOnlyBinary()
	}
}

func TestInstallerReplacesALinkAndNotItsTarget(t *testing.T) {
	c := newComputer(t)
	checkout := filepath.Join(c.home, "code with spaces", "dist", "agentbox")
	c.write(checkout, []byte("a local build"), 0o755)
	c.link(checkout, c.agentbox())
	got := c.install()
	if got.code != 0 || !strings.Contains(got.stdout, "It replaced a link to "+checkout) {
		t.Fatalf("install: %+v", got)
	}
	if string(c.read(checkout)) != "a local build" {
		t.Fatal("the installer wrote through the link")
	}
	c.expectVersion(oldVersion)
}

func TestInstallerKeepsOtherPrograms(t *testing.T) {
	c := newComputer(t)
	c.write(c.agentbox(), []byte("#!/bin/sh\necho another agentbox\n"), 0o755)
	if got := c.install(); got.code == 0 || !strings.Contains(got.stderr, "is a different program") {
		t.Fatalf("install: %+v", got)
	}
	if !bytes.Contains(c.read(c.agentbox()), []byte("another agentbox")) {
		t.Fatal("the other program is gone")
	}
}

func TestUpgradeFollowsALinkToItsOwnFile(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	link := filepath.Join(c.home, "bin", "agentbox")
	c.link(c.agentbox(), link)
	releases.change(func() { releases.latest = newVersion })
	if got := c.exec(exec.Command(link, "upgrade")); got.code != 0 {
		t.Fatalf("upgrade: %+v", got)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link is gone: %v %v", info, err)
	}
	c.expectVersion(newVersion)
}

func TestInstallerExplainsThePath(t *testing.T) {
	c := newComputer(t)
	if got := c.install(); !strings.Contains(got.stdout, "is not on your PATH") || !strings.Contains(got.stdout, `>> ~/.zshrc`) {
		t.Fatalf("not on the PATH: %+v", got)
	}
	npm := filepath.Join(c.home, "npm", "bin")
	c.link(filepath.Join(c.home, "npm", "lib", "node_modules", "@amxv", "agentbox", "bin", "agentbox.js"), filepath.Join(npm, "agentbox"))
	c.write(filepath.Join(c.home, "npm", "lib", "node_modules", "@amxv", "agentbox", "bin", "agentbox.js"), nil, 0o755)

	c.set("PATH", npm+":"+c.folder+":"+os.Getenv("PATH"))
	got := c.install()
	if !strings.Contains(got.stdout, npm+"/agentbox, and it comes first") || !strings.Contains(got.stdout, "npm uninstall -g @amxv/agentbox") || strings.Contains(got.stdout, "not on your PATH") {
		t.Fatalf("npm comes first: %+v", got)
	}
	c.set("PATH", c.folder+":"+npm+":"+os.Getenv("PATH"))
	if got := c.install(); !strings.Contains(got.stdout, "It no longer runs") {
		t.Fatalf("npm comes second: %+v", got)
	}
}

func TestUpgradeWithoutWriteAccess(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest = newVersion })
	if os.Geteuid() == 0 {
		return // Root writes anywhere.
	}
	if err := os.Chmod(c.folder, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(c.folder, 0o755)
	if got := c.run("upgrade"); got.code == 0 || !strings.Contains(got.stderr, "you can't write to "+c.folder) {
		t.Fatalf("upgrade: %+v", got)
	}
	c.expectVersion(oldVersion)
}
