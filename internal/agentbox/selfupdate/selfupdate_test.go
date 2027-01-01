package selfupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, test := range []struct {
		a, b string
		want bool
	}{
		{"1.2.0", "1.1.9", true}, {"1.10.0", "1.9.0", true}, {"2.0.0", "1.99.99", true},
		{"1.2.1", "1.2.1", false}, {"1.2.0", "1.3.0", false},
		{"", "1.0.0", false}, {"dev", "1.0.0", false}, {"1.3.0", "dev", false}, {"1.3.0-beta", "1.0.0", false}, {"1.3", "1.0.0", false}, {"1.03.0", "1.0.0", false}, {"+1.3.0", "1.0.0", false},
	} {
		if got := Newer(test.a, test.b); got != test.want {
			t.Errorf("Newer(%q, %q) = %v", test.a, test.b, got)
		}
	}
}

func TestPackageManager(t *testing.T) {
	for target, want := range map[string]string{
		"/Users/a/.local/bin/agentbox":                       "",
		"/usr/local/bin/agentbox":                            "",
		"/Users/a/go/bin/agentbox":                           "",
		"/home/npm/bin/agentbox":                             "",
		`C:\Users\a\AppData\Local\agentbox\bin\agentbox.exe`: "",
		"/Users/a/.vite-plus/packages/@amxv/agentbox/lib/node_modules/@amxv/agentbox/bin/agentbox": "npm",
		`C:\Users\a\AppData\Roaming\npm\node_modules\@amxv\agentbox\bin\agentbox.exe`:              "npm",
		"/opt/homebrew/Cellar/agentbox/0.4.0/bin/agentbox":                                         "Homebrew",
		"/Users/a/.local/share/mise/installs/agentbox/0.4.0/agentbox":                              "mise",
		`C:\Users\a\scoop\apps\agentbox\current\agentbox.exe`:                                      "Scoop",
		"/nix/store/0c1-agentbox-0.4.0/bin/agentbox":                                               "Nix",
		"/usr/bin/agentbox":                          "the system's package manager",
		"/home/a/.pkgx/agentbox/v0.4.0/bin/agentbox": "a package manager",
	} {
		if got := PackageManager(target); got != want {
			t.Errorf("PackageManager(%q) = %q, want %q", target, got, want)
		}
	}
}

func TestLatestReadsOnlyReleaseTags(t *testing.T) {
	for location, want := range map[string]string{
		"/you/agentbox/releases/tag/agentbox-cli-v1.2.3":     "1.2.3",
		"/moved/agentbox/releases/latest":                    "4.5.6", // A renamed repository redirects twice.
		"/you/agentbox/releases":                             "",
		"/you/agentbox/releases/tag/v1.2.3":                  "",
		"/you/agentbox/releases/tag/agentbox-cli-v1.2":       "",
		"/you/agentbox/releases/tag/agentbox-cli-v1.2.3-rc1": "",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/you/agentbox/releases/latest":
				http.Redirect(w, r, location, http.StatusFound)
			case "/moved/agentbox/releases/latest":
				http.Redirect(w, r, "/moved/agentbox/releases/tag/agentbox-cli-v4.5.6", http.StatusFound)
			}
		}))
		got, err := Releases{URL: server.URL + "/you/agentbox/releases"}.Latest(context.Background())
		server.Close()
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: Latest = %q, %v", location, got, err)
		}
	}
}

func TestRedirectsStayOnHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed a redirect to HTTP") }))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer secure.Close()
	err := Releases{URL: secure.URL, Client: secure.Client()}.download(context.Background(), "1.0.0", "agentbox", 10, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "without HTTPS") {
		t.Fatalf("error = %v", err)
	}
}

func TestDailyTellsAgainAfterADay(t *testing.T) {
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	daily := Daily{Folder: filepath.Join(t.TempDir(), "agentbox"), now: func() time.Time { return now }}
	if err := daily.write(dailyState{Latest: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		later time.Duration
		want  string
	}{{0, "1.1.0"}, {time.Minute, ""}, {23 * time.Hour, ""}, {time.Hour, "1.1.0"}, {-48 * time.Hour, "1.1.0"}} {
		now = now.Add(step.later)
		if got := daily.Tell("1.0.0"); got != step.want {
			t.Fatalf("after %s: told %q, want %q", step.later, got, step.want)
		}
	}
	if got := daily.Tell("1.1.0"); got != "" {
		t.Fatalf("told the installed version: %q", got)
	}
}

// Without a place to remember it, every command would repeat the check and the notice.
func TestDailyIsSilentWhenItCannotRemember(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "file", "agentbox")
	if err := os.WriteFile(filepath.Dir(folder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	daily := Daily{Folder: folder}
	if got := daily.Tell("1.0.0"); got != "" {
		t.Fatalf("told %q", got)
	}
	// A check would start this test binary again, which fails the run.
	daily.StartCheck()
}
