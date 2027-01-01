package profiles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultConfigDirForWindowsUsesRoamingAppData(t *testing.T) {
	got := defaultConfigDirForOS("windows", `C:\Users\ashray`, `C:\Users\ashray\AppData\Roaming`, "")
	want := filepath.Join(`C:\Users\ashray\AppData\Roaming`, "agentbox")
	if got != want {
		t.Fatalf("windows config dir = %q, want %q", got, want)
	}
}

func TestDefaultConfigDirForWindowsFallsBackToUserProfileLayout(t *testing.T) {
	got := defaultConfigDirForOS("windows", `C:\Users\ashray`, "", "")
	want := filepath.Join(`C:\Users\ashray`, "AppData", "Roaming", "agentbox")
	if got != want {
		t.Fatalf("windows fallback config dir = %q, want %q", got, want)
	}
}

func TestReadTypeScriptCreatedProfilesJSON(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	raw := `{
  "active_profile": "prod",
  "profiles": {
    "prod": {
      "base_url": "https://agentbox.example.com/",
      "api_key": "secret-prod"
    },
    "camel": {
      "baseUrl": "https://camel.example.com///",
      "apiKey": "secret-camel"
    }
  }
}`
	if err := os.WriteFile(DefaultConfigPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := ReadStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.ActiveProfileName != "prod" || len(store.Profiles) != 2 {
		t.Fatalf("store = %#v", store)
	}
	resolved, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Name != "prod" || resolved.BaseURL != "https://agentbox.example.com" || resolved.APIKey != "secret-prod" || resolved.Source != "config" {
		t.Fatalf("resolved = %#v", resolved)
	}
	camel, err := Resolve("camel")
	if err != nil {
		t.Fatal(err)
	}
	if camel.BaseURL != "https://camel.example.com" || camel.APIKey != "secret-camel" {
		t.Fatalf("camel = %#v", camel)
	}
}

func TestGoWrittenProfileShapeIsTypeScriptCompatible(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGENTBOX_CONFIG_DIR", dir)
	if _, err := SaveProfile(Profile{Name: "default", BaseURL: "https://example.com/", APIKey: "secret"}, true); err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		ActiveProfile string `json:"active_profile"`
		Profiles      map[string]struct {
			BaseURL string `json:"base_url"`
			APIKey  string `json:"api_key"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(bytes, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ActiveProfile != "default" || payload.Profiles["default"].BaseURL != "https://example.com" || payload.Profiles["default"].APIKey != "secret" {
		t.Fatalf("payload = %#v", payload)
	}
	info, err := os.Stat(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no such modes: the folder's own permissions protect the file.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
}

func TestUserMetadataRoundTripsAndLegacyTenantFieldsAreIgnored(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGENTBOX_CONFIG_DIR", dir)
	if _, err := SaveProfile(Profile{
		Name:     "user",
		BaseURL:  "https://example.com/",
		APIKey:   "secret",
		UserID:   "usr_123",
		KeyName:  "cli-workstation",
		AuthType: "api_key",
	}, true); err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve("user")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.UserID != "usr_123" || resolved.KeyName != "cli-workstation" || resolved.AuthType != "api_key" {
		t.Fatalf("resolved metadata = %#v", resolved.Profile)
	}

	parsed, err := ParseProfilesConfig(`[{"name":"old","base_url":"https://old.example.com","api_key":"old-key","tenant_id":"ten_old","tenant_slug":"old","tenant_name":"Old"}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 1 || parsed[0].Name != "old" || parsed[0].UserID != "" {
		t.Fatalf("parsed old shape = %#v", parsed)
	}
	bytes, err := os.ReadFile(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"tenant_id", "tenant_slug", "tenant_name"} {
		if stringContains(bytes, forbidden) {
			t.Fatalf("written profile retained legacy field %q: %s", forbidden, bytes)
		}
	}
}

func stringContains(value []byte, needle string) bool {
	return strings.Contains(string(value), needle)
}

func TestEnvProfilePrecedenceAndLegacyFallback(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	if _, err := SaveProfile(Profile{Name: "stored", BaseURL: "https://stored.example.com", APIKey: "stored-key"}, true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTBOX_PROFILES", `[{"name":"env","baseUrl":"https://env.example.com/","apiKey":"env-key"}]`)
	resolved, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Name != "env" || resolved.Source != "env" || resolved.BaseURL != "https://env.example.com" {
		t.Fatalf("resolved = %#v", resolved)
	}

	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_BASE_URL", "https://legacy.example.com/")
	t.Setenv("AGENTBOX_API_KEY", "legacy-key")
	legacy, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Name != "default" || legacy.Source != "legacy-env" || legacy.BaseURL != "https://legacy.example.com" {
		t.Fatalf("legacy = %#v", legacy)
	}
}
