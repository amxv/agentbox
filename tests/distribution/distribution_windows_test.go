package distribution

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func defaultFolder(home string) string { return filepath.Join(home, "Local", "agentbox", "bin") }

// In the default folder the installer adds it to the user's PATH. Only
// TestInstallerAddsThePath lets it, and puts the PATH back.
func installCommand(site string) *exec.Cmd {
	return powershell("$env:AGENTBOX_INSTALL_DIR = \"$env:LOCALAPPDATA\\agentbox\\bin\"; irm " + site + "/install.ps1 | iex")
}

func powershell(script string) *exec.Cmd {
	return exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
}

const userPath = "(Get-Item 'HKCU:\\Environment').GetValue('Path', '', 'DoNotExpandEnvironmentNames')"

func TestInstallerAddsThePath(t *testing.T) {
	c := newComputer(t)
	before := strings.TrimRight(c.exec(powershell(userPath)).stdout, "\r\n")
	defer func() {
		c.set("PATH_BEFORE", before)
		c.exec(powershell("Set-ItemProperty 'HKCU:\\Environment' Path $env:PATH_BEFORE -Type ExpandString"))
	}()
	// The next command on the same line already finds it.
	got := c.exec(powershell("irm " + releases.site + "/install.ps1 | iex; agentbox --version"))
	if got.code != 0 || !strings.HasSuffix(strings.TrimSpace(got.stdout), oldVersion) {
		t.Fatalf("install: %+v", got)
	}
	after := strings.TrimRight(c.exec(powershell(userPath)).stdout, "\r\n")
	if after != strings.TrimSuffix(c.folder+";"+strings.Trim(before, ";"), ";") {
		t.Fatalf("PATH = %q, was %q", after, before)
	}
	if got := c.exec(powershell("irm " + releases.site + "/install.ps1 | iex")); got.code != 0 || strings.Contains(got.stdout, "to your PATH") {
		t.Fatalf("second install: %+v", got)
	}
}

func TestInstallerReplacesARunningCommand(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest, releases.stall = newVersion, "/"+asset() })
	running := exec.Command(c.agentbox(), "upgrade")
	running.Env = c.env
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the command to run", func() bool { return len(releases.seen()) > 0 })
	releases.change(func() { releases.stall = "" })
	c.mustInstall()
	c.expectVersion(newVersion)
	_ = running.Process.Kill()
	_ = running.Wait()
}
