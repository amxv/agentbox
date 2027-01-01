// Package distribution installs and upgrades real agentbox binaries with the real
// install scripts, from a stand-in for GitHub Releases on this computer.
package distribution

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	oldVersion = "1.0.0"
	newVersion = "1.1.0"
	tagPrefix  = "agentbox-cli-v"
)

// The releases that every test installs from. Tests run one at a time and each
// one starts with fresh releases.
var (
	releases *fakeReleases
	builds   = map[string][]byte{}
	suffix   string
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	releases = &fakeReleases{}
	server := httptest.NewServer(releases)
	defer server.Close()
	releases.url = server.URL + "/amxv/agentbox/releases"
	releases.site = server.URL
	folder, err := os.MkdirTemp("", "agentbox-distribution-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(folder)
	for _, build := range []struct{ version, releasesURL string }{{oldVersion, releases.url}, {newVersion, releases.url}, {"source", ""}} {
		binary := filepath.Join(folder, build.version+suffix)
		const names = "agentbox/internal/agentbox/version."
		flags := "-s -w -X " + names + "Version=" + build.version + " -X " + names + "ReleasesURL=" + build.releasesURL
		output, err := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-ldflags", flags, "-o", binary, "agentbox/cmd/agentbox").CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "build %s: %v\n%s", build.version, err, output)
			return 1
		}
		if builds[build.version], err = os.ReadFile(binary); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return m.Run()
}

// fakeReleases answers like the releases pages of GitHub, and serves the install
// scripts as the dashboard does.
type fakeReleases struct {
	url, site string

	mu       sync.Mutex
	latest   string
	files    map[string][]byte // "1.0.0/agentbox_linux_amd64"
	stall    string            // a request for this path never finishes
	offline  bool              // every connection breaks
	requests []*http.Request
}

func (f *fakeReleases) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/install.") {
		http.ServeFile(w, r, filepath.Join("..", "..", "apps", "dashboard", "public", filepath.Base(r.URL.Path)))
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, r.Clone(r.Context()))
	latest, stall := f.latest, f.stall != "" && strings.HasSuffix(r.URL.Path, f.stall)
	path, _ := strings.CutPrefix(r.URL.Path, "/amxv/agentbox/releases")
	name, isDownload := strings.CutPrefix(path, "/download/"+tagPrefix)
	content, exists := f.files[name]
	offline := f.offline
	f.mu.Unlock()
	if offline {
		panic(http.ErrAbortHandler)
	}
	if stall {
		if exists {
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			_, _ = w.Write(content[:len(content)/2])
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
		return
	}
	switch {
	case path == "/latest" && latest != "":
		http.Redirect(w, r, f.url+"/tag/"+tagPrefix+latest, http.StatusFound)
	case strings.HasPrefix(path, "/tag/"):
	case isDownload && exists:
		_, _ = w.Write(content)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeReleases) change(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// seen returns the paths requested so far, and forgets them.
func (f *fakeReleases) seen() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	requests := f.requests
	f.requests = nil
	return requests
}

func asset() string { return "agentbox_" + runtime.GOOS + "_" + runtime.GOARCH + suffix }

func checksums(content []byte) []byte {
	sum := sha256.Sum256(content)
	return []byte("0000000000000000000000000000000000000000000000000000000000000000  agentbox_other\n" + hex.EncodeToString(sum[:]) + "  " + asset() + "\n")
}

// computer is a home folder with nothing in it but a saved profile.
type computer struct {
	t      *testing.T
	home   string
	folder string // where the installer puts the command
	env    []string
}

const savedProfiles = `{"active_profile":"work","profiles":{"work":{"base_url":"https://board.example","api_key":"agb_secret"}}}`

func newComputer(t *testing.T) *computer {
	t.Helper()
	releases.change(func() {
		releases.latest, releases.stall, releases.offline, releases.requests = oldVersion, "", false, nil
		releases.files = map[string][]byte{}
		for _, version := range []string{oldVersion, newVersion} {
			releases.files[version+"/"+asset()] = builds[version]
			releases.files[version+"/SHA256SUMS"] = checksums(builds[version])
		}
	})
	home, err := os.MkdirTemp("", "agentbox-computer-")
	if err == nil {
		home, err = filepath.EvalSymlinks(home)
	}
	if err != nil {
		t.Fatal(err)
	}
	// Not t.TempDir, which fails when a background check is still writing there.
	t.Cleanup(func() { waitFor(t, "the home folder to be free", func() bool { return os.RemoveAll(home) == nil }) })
	c := &computer{t: t, home: home}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "CI", "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "SHELL":
			continue
		}
		if !strings.HasPrefix(name, "AGENTBOX_") {
			c.env = append(c.env, entry)
		}
	}
	c.env = append(c.env, "HOME="+home, "USERPROFILE="+home, "APPDATA="+filepath.Join(home, "Roaming"), "LOCALAPPDATA="+filepath.Join(home, "Local"),
		"SHELL=/bin/zsh", "AGENTBOX_CONFIG_DIR="+filepath.Join(home, "config"), "AGENTBOX_RELEASES_URL="+releases.url)
	c.folder = defaultFolder(home)
	c.write(filepath.Join(home, "config", "profiles.json"), []byte(savedProfiles), 0o600)
	t.Cleanup(func() {
		if got := string(c.read(filepath.Join(home, "config", "profiles.json"))); got != savedProfiles {
			t.Errorf("saved profiles changed: %s", got)
		}
	})
	return c
}

func (c *computer) agentbox() string { return filepath.Join(c.folder, "agentbox"+suffix) }

func (c *computer) set(variable string, value string) { c.env = append(c.env, variable+"="+value) }

type result struct {
	stdout, stderr string
	code           int
}

func (c *computer) exec(command *exec.Cmd) result {
	c.t.Helper()
	var stdout, stderr bytes.Buffer
	command.Env, command.Stdout, command.Stderr, command.Dir = c.env, &stdout, &stderr, c.home
	err := command.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		c.t.Fatal(err)
	}
	return result{stdout.String(), stderr.String(), command.ProcessState.ExitCode()}
}

func (c *computer) run(args ...string) result {
	c.t.Helper()
	return c.exec(exec.Command(c.agentbox(), args...))
}

// install runs the command that the dashboard shows.
func (c *computer) install() result {
	c.t.Helper()
	return c.exec(installCommand(releases.site))
}

func (c *computer) mustInstall() {
	c.t.Helper()
	if got := c.install(); got.code != 0 {
		c.t.Fatalf("install: %+v", got)
	}
}

func (c *computer) expectVersion(want string) {
	c.t.Helper()
	if got := c.run("--version"); got.code != 0 || strings.TrimSpace(got.stdout) != want {
		c.t.Fatalf("installed version = %+v, want %s", got, want)
	}
}

// expectOnlyBinary fails if an install or upgrade left anything else behind.
func (c *computer) expectOnlyBinary() {
	c.t.Helper()
	entries, err := os.ReadDir(c.folder)
	if err != nil {
		c.t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "agentbox"+suffix {
		c.t.Fatalf("left in %s: %v", c.folder, entries)
	}
}

func (c *computer) write(path string, content []byte, mode os.FileMode) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, content, mode); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) read(path string) []byte {
	c.t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		c.t.Fatal(err)
	}
	return content
}

func TestInstallAndUpgrade(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	c.expectVersion(oldVersion)
	c.expectOnlyBinary()

	if got := c.run("upgrade"); got.code != 0 || got.stdout != "agentbox 1.0.0 is the latest version.\n" {
		t.Fatalf("upgrade when current: %+v", got)
	}
	releases.change(func() { releases.latest = newVersion })
	if got := c.run("upgrade", "--check"); got.code != 0 || got.stdout != "agentbox 1.1.0 is available. This is 1.0.0. To upgrade, run: agentbox upgrade\n" {
		t.Fatalf("upgrade --check: %+v", got)
	}
	c.expectVersion(oldVersion)
	if got := c.run("upgrade", "--check", "--json"); got.code != 0 || !strings.Contains(got.stdout, `"update_available": true`) || !strings.Contains(got.stdout, `"upgraded": false`) {
		t.Fatalf("upgrade --check --json: %+v", got)
	}
	got := c.run("upgrade")
	if got.code != 0 || !strings.Contains(got.stdout, "Upgraded agentbox from 1.0.0 to 1.1.0 at "+c.agentbox()) || got.stderr != "" {
		t.Fatalf("upgrade: %+v", got)
	}
	c.expectVersion(newVersion)

	releases.seen()
	if got := c.run("upgrade"); got.code != 0 || got.stdout != "agentbox 1.1.0 is the latest version.\n" {
		t.Fatalf("second upgrade: %+v", got)
	}
	if requests := releases.seen(); len(requests) != 1 {
		t.Fatalf("an upgrade with nothing to do made %d requests", len(requests))
	}
	c.expectOnlyBinary()

	// A release that was taken back is not a reason to go back.
	releases.change(func() { releases.latest = oldVersion })
	if got := c.run("upgrade"); got.code != 0 || !strings.Contains(got.stdout, "newer than the latest release, 1.0.0") {
		t.Fatalf("upgrade with an older latest release: %+v", got)
	}
	c.expectVersion(newVersion)
}

func TestInstallerUpdatesAndPinsVersions(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest = newVersion })
	c.mustInstall()
	c.expectVersion(newVersion)
	c.set("AGENTBOX_VERSION", oldVersion)
	c.mustInstall()
	c.expectVersion(oldVersion)
	c.expectOnlyBinary()
}

// Nothing that fails the check may run or replace a working command, whoever downloads it.
func TestBadReleasesAreRefused(t *testing.T) {
	name := newVersion + "/" + asset()
	sums := newVersion + "/SHA256SUMS"
	for _, test := range []struct {
		title, message string
		spoil          func()
	}{
		{"a changed binary", "does not match the checksum", func() { releases.files[name] = append([]byte("x"), builds[newVersion]...) }},
		{"a cut-off binary", "does not match the checksum", func() { releases.files[name] = builds[newVersion][:1000] }},
		{"no checksum for this system", "no checksum for " + asset(), func() {
			releases.files[sums] = bytes.ReplaceAll(releases.files[sums], []byte(asset()), []byte("agentbox_plan9_386"))
		}},
		{"two checksums for this system", "checksum for " + asset(), func() { releases.files[sums] = append(releases.files[sums], releases.files[sums]...) }},
		{"a broken checksum", "checksum for " + asset(), func() { releases.files[sums] = []byte("abc  " + asset() + "\n") }},
		{"no checksum file", "", func() { delete(releases.files, sums) }},
		{"no binary", "ould not download " + asset(), func() { delete(releases.files, name) }},
		{"a binary of another version", "", func() {
			releases.files[name] = builds[oldVersion]
			releases.files[sums] = checksums(builds[oldVersion])
		}},
		{"a binary that doesn't run", "", func() {
			releases.files[name] = []byte("not a program")
			releases.files[sums] = checksums([]byte("not a program"))
		}},
	} {
		t.Run(test.title, func(t *testing.T) {
			c := newComputer(t)
			c.mustInstall()
			releases.change(func() { releases.latest = newVersion; test.spoil() })
			for name, attempt := range map[string]func() result{"upgrade": func() result { return c.run("upgrade") }, "installer": c.install} {
				got := attempt()
				// PowerShell wraps long messages to the width of its window.
				message := strings.Join(strings.Fields(got.stderr), " ")
				if got.code == 0 || !strings.Contains(message, "Nothing was changed") || !strings.Contains(message, test.message) {
					t.Fatalf("%s: %+v", name, got)
				}
				if !bytes.Equal(c.read(c.agentbox()), builds[oldVersion]) {
					t.Fatalf("%s replaced the command", name)
				}
				c.expectVersion(oldVersion)
				c.expectOnlyBinary()
			}
		})
	}
}

func TestKilledUpgradeLeavesTheOldCommand(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest, releases.stall = newVersion, "/"+asset() })
	command := exec.Command(c.agentbox(), "upgrade")
	command.Env = c.env
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the download to start", func() bool {
		files, _ := filepath.Glob(filepath.Join(c.folder, ".agentbox-upgrade-*"))
		return len(files) == 1 && fileSize(files[0]) > 0
	})
	_ = command.Process.Kill()
	_ = command.Wait()
	c.expectVersion(oldVersion)

	// What it left is removed once no upgrade can still be using it.
	files, _ := filepath.Glob(filepath.Join(c.folder, ".agentbox-upgrade-*"))
	yesterday := time.Now().Add(-24 * time.Hour)
	for _, file := range files {
		if err := os.Chtimes(file, yesterday, yesterday); err != nil {
			t.Fatal(err)
		}
	}
	releases.change(func() { releases.stall = "" })
	if got := c.run("upgrade"); got.code != 0 {
		t.Fatalf("upgrade after a killed one: %+v", got)
	}
	c.expectVersion(newVersion)
	for _, file := range files {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", file)
		}
	}
}

func TestUpgradeLeavesPackageManagersAlone(t *testing.T) {
	for folder, message := range map[string]string{
		"lib/node_modules/@amxv/agentbox/bin": "npm uninstall -g @amxv/agentbox",
		"Cellar/agentbox/1.0.0/bin":           "belongs to Homebrew",
		"unknown-manager/agentbox/1.0.0/bin":  "belongs to a package manager",
	} {
		c := newComputer(t)
		releases.change(func() { releases.latest = newVersion })
		c.folder = filepath.Join(c.home, filepath.FromSlash(folder))
		c.write(c.agentbox(), builds[oldVersion], 0o755)
		if got := c.run("upgrade"); got.code == 0 || !strings.Contains(got.stderr, "Nothing was changed") || !strings.Contains(got.stderr, message) {
			t.Fatalf("%s: %+v", folder, got)
		}
		if got := c.run("upgrade", "--check"); got.code != 0 || !strings.Contains(got.stdout, "1.1.0 is available") || strings.Contains(got.stdout, "run: agentbox upgrade") {
			t.Fatalf("%s: %+v", folder, got)
		}
		c.expectVersion(oldVersion)
		c.expectOnlyBinary()
	}
}

func TestSourceBuildsNeitherUpgradeNorCheck(t *testing.T) {
	c := newComputer(t)
	c.write(c.agentbox(), builds["source"], 0o755)
	if got := c.run("upgrade"); got.code == 0 || !strings.Contains(got.stderr, "built from source") {
		t.Fatalf("upgrade: %+v", got)
	}
	c.run("profiles")
	time.Sleep(300 * time.Millisecond)
	if requests := releases.seen(); len(requests) != 0 {
		t.Fatalf("a source build made %d requests", len(requests))
	}
}

func (c *computer) state() string { return filepath.Join(c.home, "config", "update-check.json") }

// checkInBackground runs a command that is due for a check, and waits for the check.
func (c *computer) checkInBackground() {
	c.t.Helper()
	if got := c.run("profiles"); got.code != 0 || got.stderr != "" {
		c.t.Fatalf("the command that starts the check: %+v", got)
	}
	waitFor(c.t, "the background check", func() bool {
		content, _ := os.ReadFile(c.state())
		return bytes.Contains(content, []byte(newVersion))
	})
}

func TestDailyCheckTellsOnceADay(t *testing.T) {
	c := newComputer(t)
	c.mustInstall()
	releases.change(func() { releases.latest = newVersion })
	releases.seen()
	c.write(c.state(), []byte(`{"checked_at":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o644)
	plain := c.run("profiles", "--json")
	if err := os.Remove(c.state()); err != nil {
		t.Fatal(err)
	}
	c.checkInBackground()
	requests := releases.seen()
	if len(requests) != 1 || requests[0].Method != http.MethodHead || !strings.HasSuffix(requests[0].URL.String(), "/releases/latest") {
		t.Fatalf("the check made %d requests: %+v", len(requests), requests)
	}
	// It says nothing about who is asking.
	for name, values := range requests[0].Header {
		if name != "User-Agent" || strings.Join(values, "") != "agentbox" {
			t.Fatalf("the check sent %s: %v", name, values)
		}
	}

	if got := c.run("profiles", "--json"); got != plain {
		t.Fatalf("JSON output changed: %+v, was %+v", got, plain)
	}
	if got := c.run("get"); got.code == 0 || strings.Contains(got.stderr, "is available") {
		t.Fatalf("a failed command: %+v", got)
	}
	told := c.run("profiles")
	if told.stderr != "\nagentbox 1.1.0 is available. This is 1.0.0. To upgrade, run: agentbox upgrade\n" || strings.Contains(told.stdout, "1.1.0") || told.code != 0 {
		t.Fatalf("the notice: %+v", told)
	}
	if got := c.run("profiles"); got.stderr != "" || got.stdout != told.stdout {
		t.Fatalf("a second notice on the same day: %+v", got)
	}
	if requests := releases.seen(); len(requests) != 0 {
		t.Fatalf("a second check on the same day: %d requests", len(requests))
	}

	c.write(c.state(), []byte(`{"checked_at":"2020-01-01T00:00:00Z","told_at":"2020-01-01T00:00:00Z","latest":"1.1.0"}`), 0o644)
	if got := c.run("profiles"); !strings.Contains(got.stderr, "1.1.0 is available") {
		t.Fatalf("the next day: %+v", got)
	}
	waitFor(t, "the next day's check", func() bool { return len(releases.seen()) == 1 })

	if got := c.run("upgrade"); got.code != 0 {
		t.Fatalf("upgrade: %+v", got)
	}
	c.write(c.state(), []byte(`{"latest":"1.1.0"}`), 0o644)
	if got := c.run("profiles"); got.stderr != "" {
		t.Fatalf("a notice about the installed version: %+v", got)
	}
}

func TestDailyCheckCanBeTurnedOff(t *testing.T) {
	for _, variable := range []string{"AGENTBOX_NO_UPDATE_CHECK", "CI"} {
		c := newComputer(t)
		c.mustInstall()
		c.set(variable, "1")
		c.write(c.state(), []byte(`{"latest":"1.1.0"}`), 0o644)
		releases.seen()
		if got := c.run("profiles"); got.code != 0 || got.stderr != "" {
			t.Fatalf("%s: %+v", variable, got)
		}
		time.Sleep(300 * time.Millisecond)
		if requests := releases.seen(); len(requests) != 0 {
			t.Fatalf("%s: %d requests", variable, len(requests))
		}
	}
}

// A server that never answers, no connection and a broken state file all leave
// a command as fast and as quiet as without the check.
func TestDailyCheckNeverGetsInTheWay(t *testing.T) {
	for title, prepare := range map[string]func(*computer){
		"no answer":    func(*computer) { releases.change(func() { releases.stall = "/latest" }) },
		"offline":      func(*computer) { releases.change(func() { releases.offline = true }) },
		"no release":   func(*computer) { releases.change(func() { releases.latest = "" }) },
		"broken state": func(c *computer) { c.write(c.state(), []byte("{"), 0o644) },
	} {
		c := newComputer(t)
		c.mustInstall()
		prepare(c)
		started := time.Now()
		got := c.run("profiles")
		if elapsed := time.Since(started); elapsed > 3*time.Second { // The check itself gives up after 5.
			t.Fatalf("%s: the command took %s", title, elapsed)
		}
		if got.code != 0 || got.stderr != "" || !strings.Contains(got.stdout, "https://board.example") {
			t.Fatalf("%s: %+v", title, got)
		}
		waitFor(t, "the background check", func() bool { return len(releases.seen()) > 0 })
	}
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if done() {
			return
		}
	}
	t.Fatalf("waited too long for %s", what)
}
