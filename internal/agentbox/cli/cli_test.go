package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentbox/internal/agentbox/assets"
	authpkg "agentbox/internal/agentbox/auth"
	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/httpapi"
	"agentbox/internal/agentbox/profiles"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
	"agentbox/internal/agentbox/version"
)

func setThreadVisibilityForTest(ctx context.Context, repository interface {
	ManageThreadVisibility(context.Context, string, string, types.ManageThreadVisibilityInput) (types.ManagedThreadVisibility, error)
}, userID string, threadID string, desiredTeamIDs []string) (types.ThreadVisibility, error) {
	current, err := repository.ManageThreadVisibility(ctx, userID, threadID, types.ManageThreadVisibilityInput{})
	if err != nil {
		return types.ThreadVisibility{}, err
	}
	desired := map[string]bool{}
	for _, teamID := range desiredTeamIDs {
		desired[teamID] = true
	}
	currentIDs := map[string]bool{}
	input := types.ManageThreadVisibilityInput{}
	for _, team := range current.SharedTeams {
		currentIDs[team.ID] = true
		if !desired[team.ID] {
			input.RemoveTeams = append(input.RemoveTeams, team.ID)
		}
	}
	for _, teamID := range desiredTeamIDs {
		if !currentIDs[teamID] {
			input.AddTeams = append(input.AddTeams, teamID)
		}
	}
	state, err := repository.ManageThreadVisibility(ctx, userID, threadID, input)
	if err != nil {
		return types.ThreadVisibility{}, err
	}
	return types.ThreadVisibility{ThreadID: state.ThreadID, OwnerUserID: state.OwnerUserID, SharedTeams: state.SharedTeams}, nil
}

func TestCLIGlobalVersionFlags(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"-V"}, {"version"}} {
		var out bytes.Buffer
		var stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil)}
		if code := runner.Run(args); code != 0 {
			t.Fatalf("%v failed: code=%d stderr=%s", args, code, stderr.String())
		}
		if got := strings.TrimSpace(out.String()); got != version.Version {
			t.Fatalf("%v output = %q, want %q", args, got, version.Version)
		}
	}
}

func dbHashForTest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestCLIHelpOutput(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"--help"}, []string{"Usage: agentbox [options] <command>", "Commands:", "mcp-url", "owner"}},
		{[]string{"-h"}, []string{"Usage: agentbox [options] <command>", "profiles"}},
		{[]string{"profiles", "--help"}, []string{"Usage: agentbox profiles [options] [command]", "add <name>"}},
		{[]string{"profiles", "add", "--help"}, []string{"Usage: agentbox profiles add <name>", "--base-url <url>"}},
		{[]string{"doctor", "--help"}, []string{"Usage: agentbox doctor", "authenticated API access"}},
		{[]string{"owner", "--help"}, []string{"Usage: agentbox owner setup-token", "permanent deployment owner"}},
		{[]string{"owner", "setup-token", "--help"}, []string{"Usage: agentbox owner setup-token", "permanent deployment owner"}},
		{[]string{"deploy", "vercel", "--help"}, []string{"Usage: agentbox deploy vercel", "does not mutate Vercel"}},
		{[]string{"login", "--help"}, []string{"Usage: agentbox login", "user-owned credential"}},
		{[]string{"mcp-url", "--help"}, []string{"Usage: agentbox mcp-url", "user and actor diagnostics"}},
		{[]string{"connect", "--help"}, []string{"Usage: agentbox connect chatgpt", "signs in through the browser"}},
		{[]string{"connect", "chatgpt", "--help"}, []string{"Usage: agentbox connect chatgpt", "signs in through the browser"}},
		{[]string{"raycast-key", "--help"}, []string{"Usage: agentbox raycast-key <installation-label>", "Raycast"}},
		{[]string{"keys", "create", "--help"}, []string{"Usage: agentbox keys create <name>", "signed-in profile's user"}},
		{[]string{"keys", "list", "--help"}, []string{"Usage: agentbox keys list", "signed-in profile's user"}},
		{[]string{"keys", "rotate", "--help"}, []string{"Usage: agentbox keys rotate <credential-id>", "stable ID"}},
		{[]string{"keys", "revoke", "--help"}, []string{"Usage: agentbox keys revoke <credential-id>", "stable ID"}},
		{[]string{"search", "--help"}, []string{"Usage: agentbox search <query>", "message counts"}},
		{[]string{"create", "--help"}, []string{"--message <body>", "first message"}},
		{[]string{"get", "--help"}, []string{"Usage: agentbox get <thr_...|msg_...>", "5,000 body characters", "--full", "-o/--output"}},
		{[]string{"download", "--help"}, []string{"--attachment <number>", "destination directory", "destination file"}},
		{[]string{"visibility", "--help"}, []string{"Usage: agentbox visibility <thread-id>", "atomically change", "--share-team"}},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		var stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil)}
		if code := runner.Run(tc.args); code != 0 {
			t.Fatalf("%v failed: code=%d stderr=%s", tc.args, code, stderr.String())
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("%v output missing %q:\n%s", tc.args, want, out.String())
			}
		}
		if stderr.Len() != 0 {
			t.Fatalf("%v wrote stderr: %s", tc.args, stderr.String())
		}
	}
}

func TestCLIPlainHTTPErrorIsReadable(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "page not found", http.StatusNotFound)
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"get", "msg_missing"}); code == 0 {
		t.Fatal("plain HTTP 404 unexpectedly succeeded")
	}
	if !strings.Contains(stderr.String(), "Request failed with HTTP 404: page not found") {
		t.Fatalf("plain HTTP error = %q", stderr.String())
	}
	if strings.Contains(stderr.String(), "invalid character") {
		t.Fatalf("plain HTTP error leaked JSON decoder failure: %q", stderr.String())
	}
}

func TestCLIRequiresEnvOrProfileWithActionableMessage(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_BASE_URL", "")
	t.Setenv("AGENTBOX_URL", "")
	t.Setenv("AGENTBOX_API_KEY", "")
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil)}

	if code := runner.Run([]string{"list"}); code == 0 {
		t.Fatal("list without config unexpectedly succeeded")
	}

	got := stderr.String()
	if !strings.Contains(got, "Set AGENTBOX_BASE_URL and AGENTBOX_API_KEY or configure profiles in") {
		t.Fatalf("stderr missing env guidance: %s", got)
	}
	if !strings.Contains(got, "profiles.json") {
		t.Fatalf("stderr missing config path: %s", got)
	}
}

func TestCLIMCPURLPrintsPlainURL(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"mcp-url"}); code != 0 {
		t.Fatalf("mcp-url failed: code=%d stderr=%s", code, stderr.String())
	}
	want := server.URL + "/api/mcp"
	if got := strings.TrimSpace(out.String()); got != want {
		t.Fatalf("mcp-url output = %q, want %q", got, want)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"mcp-url", "--json"}); code != 0 {
		t.Fatalf("mcp-url --json failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), `"mcp_url": "`+want+`"`) || !strings.Contains(out.String(), `"profile": "local"`) {
		t.Fatalf("mcp-url json output = %s", out.String())
	}
	if strings.Contains(out.String(), "key=") || !strings.Contains(out.String(), `"auth"`) {
		t.Fatalf("mcp-url json missing diagnostics = %s", out.String())
	}
}

func TestCLIProfilesAddPersistsOnboardingIdentityMetadata(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{
		"profiles", "add", "local",
		"--base-url", server.URL,
		"--api-key", "dev-key",
		"--user-id", "usr_onboarding",
		"--key-name", "Local CLI",
		"--auth-type", "api_key",
		"--activate",
	}); code != 0 {
		t.Fatalf("profiles add failed: code=%d stderr=%s", code, stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"profiles", "show", "local", "--json"}); code != 0 {
		t.Fatalf("profiles show failed: code=%d stderr=%s", code, stderr.String())
	}
	profileJSON := out.String()
	if !strings.Contains(profileJSON, `"user_id": "usr_onboarding"`) || !strings.Contains(profileJSON, `"key_name": "Local CLI"`) || !strings.Contains(profileJSON, `"auth_type": "api_key"`) {
		t.Fatalf("profile metadata output=%s", profileJSON)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"list"}); code != 0 {
		t.Fatalf("onboarding profile could not list: code=%d stderr=%s", code, stderr.String())
	}
}

func TestCLIProfilesAndThreadCommands(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}

	code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate", "--json"})
	if code != 0 {
		t.Fatalf("profiles add failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), `"saved_profile": "local"`) {
		t.Fatalf("profiles add output = %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"create", "CLI thread"})
	if code != 0 {
		t.Fatalf("create failed: code=%d stderr=%s", code, stderr.String())
	}
	createdFields := strings.Split(strings.TrimSpace(out.String()), "\t")
	if len(createdFields) != 2 || !strings.HasPrefix(createdFields[0], "thr_") || createdFields[1] != "CLI thread" {
		t.Fatalf("create output = %q", out.String())
	}
	threadID := createdFields[0]

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"create", "Initial CLI thread", "--message", "first message from cli", "--plain", "--json"})
	if code != 0 {
		t.Fatalf("create with message failed: code=%d stderr=%s", code, stderr.String())
	}
	var createdWithMessage struct {
		Thread struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"thread"`
		Message struct {
			ThreadID        string  `json:"thread_id"`
			Body            string  `json:"body"`
			BodyContentType *string `json:"body_content_type"`
		} `json:"message"`
	}
	if err := json.Unmarshal(out.Bytes(), &createdWithMessage); err != nil {
		t.Fatal(err)
	}
	if createdWithMessage.Thread.Title != "Initial CLI thread" || createdWithMessage.Message.ThreadID != createdWithMessage.Thread.ID || createdWithMessage.Message.Body != "first message from cli" {
		t.Fatalf("created with message = %#v", createdWithMessage)
	}
	if createdWithMessage.Message.BodyContentType == nil || *createdWithMessage.Message.BodyContentType != "text/plain" {
		t.Fatalf("created message content type = %#v", createdWithMessage.Message.BodyContentType)
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"post", threadID, "hello from cli"})
	if code != 0 {
		t.Fatalf("post failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), "msg_") {
		t.Fatalf("post output = %q", out.String())
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"get", threadID})
	if code != 0 {
		t.Fatalf("get failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "# CLI thread") || !strings.Contains(out.String(), "hello from cli") || !strings.Contains(out.String(), "Seed · dev") || !strings.Contains(out.String(), "Visibility: Private") {
		t.Fatalf("get output = %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"list", "--json"})
	if code != 0 {
		t.Fatalf("list failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), `"threads"`) || !strings.Contains(out.String(), "CLI thread") || !strings.Contains(out.String(), `"private": true`) || !strings.Contains(out.String(), `"created_by_user_display_name": "Seed"`) || !strings.Contains(out.String(), `"created_by_actor_name": "dev"`) {
		t.Fatalf("list output = %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"list"})
	if code != 0 {
		t.Fatalf("plain list failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Private · Created by Seed · dev") {
		t.Fatalf("plain list metadata = %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"search", "first message", "--json"})
	if code != 0 {
		t.Fatalf("search failed: code=%d stderr=%s", code, stderr.String())
	}
	var searchPayload struct {
		Threads []struct {
			Title                    string                        `json:"title"`
			CreatedByUserDisplayName *string                       `json:"created_by_user_display_name"`
			CreatedByActorName       *string                       `json:"created_by_actor_name"`
			MessageCount             int                           `json:"message_count"`
			LastMessagePreview       string                        `json:"last_message_preview"`
			MatchedSnippets          []string                      `json:"matched_snippets"`
			VisibilitySummary        types.ThreadVisibilitySummary `json:"visibility_summary"`
		} `json:"threads"`
	}
	if err := json.Unmarshal(out.Bytes(), &searchPayload); err != nil {
		t.Fatal(err)
	}
	if len(searchPayload.Threads) == 0 || searchPayload.Threads[0].Title != "Initial CLI thread" || searchPayload.Threads[0].MessageCount != 1 || searchPayload.Threads[0].LastMessagePreview == "" || !searchPayload.Threads[0].VisibilitySummary.Private || searchPayload.Threads[0].CreatedByUserDisplayName == nil || *searchPayload.Threads[0].CreatedByUserDisplayName != "Seed" || searchPayload.Threads[0].CreatedByActorName == nil || *searchPayload.Threads[0].CreatedByActorName != "dev" {
		t.Fatalf("search payload = %#v", searchPayload)
	}

	out.Reset()
	stderr.Reset()
	code = runner.Run([]string{"search", "first message", "--created-by", "dev"})
	if code != 0 {
		t.Fatalf("search text failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Initial CLI thread") || !strings.Contains(out.String(), "first message from cli") || !strings.Contains(out.String(), "Private · Created by Seed · dev") {
		t.Fatalf("search text output = %s", out.String())
	}
}

func TestAttributionLabelUsesSnapshotsAndLegacyFallback(t *testing.T) {
	user := "Ashray"
	actor := "ChatGPT"
	if got := attributionLabel(&user, &actor, "legacy"); got != "Ashray · ChatGPT" {
		t.Fatalf("snapshot attribution = %q", got)
	}
	if got := attributionLabel(nil, nil, " Legacy agent "); got != " Legacy agent " {
		t.Fatalf("legacy attribution = %q", got)
	}
	if got := attributionLabel(nil, nil, ""); got != "Agentbox user" {
		t.Fatalf("empty attribution = %q", got)
	}
}

func TestCLIGetUsesProgressiveDisclosureAndSafeFileOutput(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")

	largeBody := strings.Repeat("x", 7000)
	markdown := "text/markdown"
	pdf := "application/pdf"
	fixture := thread{
		ID:        "thr_large",
		Title:     "Large report",
		CreatedAt: "2026-08-16T00:00:00.000Z",
		UpdatedAt: "2026-08-16T00:01:00.000Z",
		CreatedBy: "Local CLI",
		Messages: []message{
			{
				ID:        "msg_short",
				ThreadID:  "thr_large",
				Author:    "Local CLI",
				Body:      "hello",
				CreatedAt: "2026-08-16T00:00:00.000Z",
			},
			{
				ID:              "msg_large",
				ThreadID:        "thr_large",
				Author:          "Local CLI",
				Body:            largeBody,
				BodyContentType: &markdown,
				CreatedAt:       "2026-08-16T00:01:00.000Z",
				Assets: []asset{{
					ID:        "asset_report",
					FileName:  "report.pdf",
					MimeType:  &pdf,
					SizeBytes: 123,
				}},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/api/threads/thr_large":
			_ = json.NewEncoder(w).Encode(map[string]any{"thread": fixture})
		case "/api/messages/msg_large":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": fixture.Messages[1]})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}

	if code := runner.Run([]string{"get", "thr_large"}); code != 0 {
		t.Fatalf("thread peek failed: code=%d stderr=%s", code, stderr.String())
	}
	threadPeek := out.String()
	for _, want := range []string{
		"Body preview: showing 5000 of 7005 characters",
		"## Message msg_short",
		"## Message msg_large",
		"Characters: 7000",
		"[1] report.pdf · application/pdf · 123 bytes · asset_report",
		"Showing 4995 of 7000 characters.",
		"View complete message: agentbox get msg_large --full",
		"Save complete message: agentbox get msg_large -o message.md",
	} {
		if !strings.Contains(threadPeek, want) {
			t.Fatalf("thread peek missing %q:\n%s", want, threadPeek)
		}
	}
	if strings.Contains(threadPeek, largeBody) {
		t.Fatal("thread peek dumped the complete large message body")
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large"}); code != 0 {
		t.Fatalf("message peek failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Showing 5000 of 7000 characters.") || strings.Contains(out.String(), largeBody) {
		t.Fatalf("message peek did not stay bounded: %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large", "--full"}); code != 0 {
		t.Fatalf("message full failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), largeBody) || strings.Contains(out.String(), "Showing 5000") {
		t.Fatalf("message full output was not complete: %s", out.String())
	}

	messagePath := filepath.Join(t.TempDir(), "report.md")
	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large", "-o", messagePath}); code != 0 {
		t.Fatalf("message output failed: code=%d stderr=%s", code, stderr.String())
	}
	saved, err := os.ReadFile(messagePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != largeBody {
		t.Fatalf("saved message body length=%d, want exact %d", len(saved), len(largeBody))
	}
	if strings.Contains(out.String(), largeBody) || !strings.Contains(out.String(), "Saved 1 message (7000 characters, 7000 bytes)") {
		t.Fatalf("message output summary = %s", out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large", "-o", messagePath}); code == 0 {
		t.Fatal("message output unexpectedly overwrote an existing file")
	}
	if !strings.Contains(stderr.String(), "use --force to overwrite") {
		t.Fatalf("overwrite error = %s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large", "-o", messagePath, "--force"}); code != 0 {
		t.Fatalf("forced message output failed: code=%d stderr=%s", code, stderr.String())
	}

	threadPath := filepath.Join(t.TempDir(), "thread.md")
	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "thr_large", "-o", threadPath}); code != 0 {
		t.Fatalf("thread output failed: code=%d stderr=%s", code, stderr.String())
	}
	threadFile, err := os.ReadFile(threadPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(threadFile), "## Message `msg_large`") || !strings.Contains(string(threadFile), largeBody) {
		t.Fatalf("thread output was not complete markdown: %s", string(threadFile))
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", "msg_large", "--json"}); code != 0 {
		t.Fatalf("message json failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), largeBody) {
		t.Fatal("explicit JSON output did not retain the complete structured message")
	}
}

func TestCLIDownloadSelectedAttachmentUsesPeekNumberAndNamedFile(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")

	firstPayload := "first attachment"
	secondPayload := "second attachment"
	var server *httptest.Server
	signedHits := map[string]int{}
	r2Hits := map[string]int{}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads/thr_selected":
			w.Header().Set("content-type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"thread": thread{
				ID: "thr_selected",
				Messages: []message{{
					ID: "msg_files",
					Assets: []asset{
						{ID: "asset_first", FileName: "first.txt", SizeBytes: int64(len(firstPayload))},
						{ID: "asset_second", FileName: "second.bin", SizeBytes: int64(len(secondPayload))},
					},
				}},
			}})
		case "/api/assets/asset_first/download-url":
			signedHits["first"]++
			_ = json.NewEncoder(w).Encode(map[string]string{"download_url": server.URL + "/r2/first"})
		case "/api/assets/asset_second/download-url":
			signedHits["second"]++
			_ = json.NewEncoder(w).Encode(map[string]string{"download_url": server.URL + "/r2/second"})
		case "/r2/first":
			r2Hits["first"]++
			_, _ = w.Write([]byte(firstPayload))
		case "/r2/second":
			r2Hits["second"]++
			_, _ = w.Write([]byte(secondPayload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")

	outputPath := filepath.Join(t.TempDir(), "renamed-file.pdf")
	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"download", "thr_selected", "--attachment", "2", "-o", outputPath}); code != 0 {
		t.Fatalf("selected download failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}
	saved, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != secondPayload || signedHits["second"] != 1 || r2Hits["second"] != 1 || signedHits["first"] != 0 || r2Hits["first"] != 0 {
		t.Fatalf("selected download saved=%q signed=%#v r2=%#v", saved, signedHits, r2Hits)
	}
	if !strings.Contains(out.String(), "Saved attachment 2 (second.bin, application/octet-stream") || !strings.Contains(out.String(), outputPath) {
		t.Fatalf("selected download summary = %s", out.String())
	}

	existingPath := filepath.Join(t.TempDir(), "existing.txt")
	if err := os.WriteFile(existingPath, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"download", "thr_selected", "--attachment", "1", "-o", existingPath}); code == 0 {
		t.Fatal("selected download unexpectedly overwrote an existing file")
	}
	if signedHits["first"] != 0 || !strings.Contains(stderr.String(), "use --force to overwrite") {
		t.Fatalf("overwrite guard signed=%#v stderr=%s", signedHits, stderr.String())
	}
}

func TestCLIVisibilityReadsAndMutatesAtomically(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	repo := &db.MemoryRepository{}
	authContext := types.AuthContext{
		UserID:          "usr_visibility_cli",
		UserDisplayName: "Visibility CLI",
		SubjectType:     types.AuthSubjectUserSession,
		ActorName:       "Web dashboard",
	}
	repo.Users = append(repo.Users, types.User{ID: authContext.UserID, Email: "visibility-cli@example.com", DisplayName: authContext.UserDisplayName})
	svc := service.New(repo, &assets.FakeStore{})
	if _, err := svc.CreateAPIKeyWithScopes(t.Context(), authContext, "dev", []string{"threads:read", "threads:write", "assets:read", "assets:write", "mcp:use"}); err != nil {
		t.Fatal(err)
	}
	repo.APIKeys[0].Key = "visibility-dev-key"
	repo.APIKeys[0].TokenHash = dbHashForTest("visibility-dev-key")
	svc = service.New(repo, &assets.FakeStore{})

	oldTeam, err := repo.CreateTeam(t.Context(), "cli-old", "CLI Old")
	if err != nil {
		t.Fatal(err)
	}
	newTeam, err := repo.CreateTeam(t.Context(), "cli-new", "CLI New")
	if err != nil {
		t.Fatal(err)
	}
	unavailableTeam, err := repo.CreateTeam(t.Context(), "cli-unavailable", "CLI Unavailable")
	if err != nil {
		t.Fatal(err)
	}
	for _, teamID := range []string{oldTeam.ID, newTeam.ID} {
		if _, err := repo.AddTeamMember(t.Context(), teamID, authContext.UserID); err != nil {
			t.Fatal(err)
		}
	}
	thread, err := svc.CreateThread(t.Context(), authContext, "CLI visibility thread")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setThreadVisibilityForTest(t.Context(), repo, authContext.UserID, thread.ID, []string{oldTeam.ID}); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(httpapi.NewServer(config.Config{AppPublicURL: "https://agentbox.example"}, svc))
	defer server.Close()
	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "visibility", "--base-url", server.URL, "--api-key", "visibility-dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: code=%d stderr=%s", code, stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID}); code != 0 {
		t.Fatalf("visibility read failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "CLI Old (cli-old)") || !strings.Contains(out.String(), "CLI New (cli-new)") || !strings.Contains(out.String(), "Public: Off") {
		t.Fatalf("visibility text output=%s", out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{
		"visibility", thread.ID,
		"--share-team", "cli-new",
		"--share-team", newTeam.ID,
		"--unshare-team", oldTeam.ID,
		"--publish",
		"--json",
	}); code != 0 {
		t.Fatalf("visibility mutation failed: code=%d stderr=%s", code, stderr.String())
	}
	var mutated struct {
		Visibility types.ManagedThreadVisibility `json:"visibility"`
	}
	if err := json.Unmarshal(out.Bytes(), &mutated); err != nil {
		t.Fatal(err)
	}
	if len(mutated.Visibility.SharedTeams) != 1 || mutated.Visibility.SharedTeams[0].ID != newTeam.ID || !mutated.Visibility.Public || !strings.HasPrefix(mutated.Visibility.PublicURL, "https://agentbox.example/share/agpub_") {
		t.Fatalf("visibility mutation=%#v", mutated.Visibility)
	}
	firstPublicURL := mutated.Visibility.PublicURL
	firstMarkdownURL := mutated.Visibility.PublicMarkdownURL
	if firstMarkdownURL != firstPublicURL+".md" {
		t.Fatalf("visibility markdown URL=%q want=%q", firstMarkdownURL, firstPublicURL+".md")
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID}); code != 0 {
		t.Fatalf("visibility published text failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Public: "+firstPublicURL) || !strings.Contains(out.String(), "Markdown: "+firstMarkdownURL) {
		t.Fatalf("visibility published text output=%s", out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID, "--json"}); code != 0 {
		t.Fatalf("visibility redisplay failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), firstPublicURL) || !strings.Contains(out.String(), `"slug": "cli-new"`) {
		t.Fatalf("visibility redisplay output=%s", out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID, "--regenerate-public-link", "--json"}); code != 0 {
		t.Fatalf("visibility regenerate failed: code=%d stderr=%s", code, stderr.String())
	}
	var regenerated struct {
		Visibility types.ManagedThreadVisibility `json:"visibility"`
	}
	if err := json.Unmarshal(out.Bytes(), &regenerated); err != nil {
		t.Fatal(err)
	}
	if regenerated.Visibility.PublicURL == "" || regenerated.Visibility.PublicURL == firstPublicURL {
		t.Fatalf("regenerated visibility=%#v", regenerated.Visibility)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID, "--publish", "--unpublish"}); code == 0 {
		t.Fatal("conflicting public flags unexpectedly succeeded")
	}
	if !strings.Contains(stderr.String(), "Use only one of --publish or --unpublish") {
		t.Fatalf("conflicting public flags stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID, "--share-team", unavailableTeam.Slug}); code == 0 {
		t.Fatal("unavailable team share unexpectedly succeeded")
	}
	if !strings.Contains(stderr.String(), "TEAM_NOT_AVAILABLE") {
		t.Fatalf("unavailable team stderr=%s", stderr.String())
	}
	state, err := repo.ManageThreadVisibility(t.Context(), authContext.UserID, thread.ID, types.ManageThreadVisibilityInput{})
	if err != nil || len(state.SharedTeams) != 1 || state.SharedTeams[0].ID != newTeam.ID || !state.Public {
		t.Fatalf("failed mutation changed state=%#v err=%v", state, err)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"visibility", thread.ID, "--unpublish", "--json"}); code != 0 {
		t.Fatalf("visibility unpublish failed: code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(out.String(), `"public": true`) || !strings.Contains(out.String(), `"public": false`) {
		t.Fatalf("unpublish output=%s", out.String())
	}
}

func TestCLIPostMultipartAsset(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()
	assetPath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(assetPath, []byte("asset body"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"create", "Asset thread"}); code != 0 {
		t.Fatalf("create failed: stderr=%s", stderr.String())
	}
	threadID := strings.Split(strings.TrimSpace(out.String()), "\t")[0]

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"post", threadID, "with asset", "--asset", assetPath, "--json"}); code != 0 {
		t.Fatalf("post asset failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(out.String(), `"file_name": "note.txt"`) || !strings.Contains(out.String(), `"size_bytes": 10`) {
		t.Fatalf("post asset output = %s", out.String())
	}
}

func TestCLIPostReadsPipedStdin(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader([]byte("hello from stdin")), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"create", "stdin thread"}); code != 0 {
		t.Fatalf("create failed: stderr=%s", stderr.String())
	}
	threadID := strings.Split(strings.TrimSpace(out.String()), "\t")[0]

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"post", threadID}); code != 0 {
		t.Fatalf("post failed: code=%d stderr=%s", code, stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"get", threadID, "--json"}); code != 0 {
		t.Fatalf("get failed: code=%d stderr=%s", code, stderr.String())
	}
	var payload struct {
		Thread struct {
			Messages []struct {
				Body            string  `json:"body"`
				BodyContentType *string `json:"body_content_type"`
			} `json:"messages"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload.Thread.Messages[len(payload.Thread.Messages)-1].Body; got != "hello from stdin" {
		t.Fatalf("stdin body = %q", got)
	}
	if got := payload.Thread.Messages[len(payload.Thread.Messages)-1].BodyContentType; got == nil || *got != "text/plain" {
		t.Fatalf("stdin content type = %#v", got)
	}
}

func TestCLIPostAutoDetectsMarkdownFile(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()
	messagePath := filepath.Join(t.TempDir(), "handoff.md")
	if err := os.WriteFile(messagePath, []byte("# Handoff\n\n| Task | Status |\n| --- | --- |\n| Render markdown | Done |\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"create", "markdown thread"}); code != 0 {
		t.Fatalf("create failed: stderr=%s", stderr.String())
	}
	threadID := strings.Split(strings.TrimSpace(out.String()), "\t")[0]

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"post", threadID, "--file", messagePath, "--json"}); code != 0 {
		t.Fatalf("post markdown failed: code=%d stderr=%s", code, stderr.String())
	}
	var payload struct {
		Message struct {
			BodyContentType *string `json:"body_content_type"`
		} `json:"message"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Message.BodyContentType == nil || *payload.Message.BodyContentType != "text/markdown" {
		t.Fatalf("markdown content type = %#v", payload.Message.BodyContentType)
	}
}

func TestCLIDoctorChecksSignedDownloadURL(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"doctor"}); code != 0 {
		t.Fatalf("doctor failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}
	if !strings.Contains(out.String(), "signed download URL") || !strings.Contains(out.String(), "seed.txt") {
		t.Fatalf("doctor output = %s", out.String())
	}
}

func TestCLIDownloadStreamsSignedR2BytesDirectlyToDisk(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")

	const payload = "direct r2 attachment bytes"
	var server *httptest.Server
	r2Hits := 0
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads/thr_download":
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"thread":{"id":"thr_download","messages":[{"id":"msg_download","assets":[{"id":"asset_download","file_name":"fixture.bin","size_bytes":26}]}]}}`))
		case "/api/assets/asset_download/download-url":
			w.Header().Set("content-type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"download_url": server.URL + "/r2/signed-object"})
		case "/r2/signed-object":
			r2Hits++
			_, _ = w.Write([]byte(payload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")

	outputDir := filepath.Join(t.TempDir(), "downloads")
	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"download", "thr_download", "--output", outputDir}); code != 0 {
		t.Fatalf("download failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}

	contents, err := os.ReadFile(filepath.Join(outputDir, "asset_download-fixture.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != payload {
		t.Fatalf("downloaded bytes = %q, want %q", contents, payload)
	}
	if r2Hits != 1 {
		t.Fatalf("direct R2 GET count = %d, want 1", r2Hits)
	}
	if !strings.Contains(out.String(), "Saved 1 attachment") {
		t.Fatalf("download output = %s", out.String())
	}
}

func TestCLIConnectChatGPTPrintsMCPInstructions(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"connect", "chatgpt"}); code != 0 {
		t.Fatalf("connect chatgpt failed: code=%d stderr=%s", code, stderr.String())
	}
	output := out.String()
	if !strings.Contains(output, "MCP URL: "+server.URL+"/api/mcp\n") || strings.Contains(output, "key=") || strings.Contains(output, "API key") {
		t.Fatalf("connect output missing mcp url: %s", output)
	}
	if !strings.Contains(output, "Add custom MCP server") || !strings.Contains(output, "select OAuth") {
		t.Fatalf("connect output missing ChatGPT instructions: %s", output)
	}
}

func TestCLIRaycastKeyPrintsPreferences(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"profiles", "add", "local", "--base-url", server.URL, "--api-key", "dev-key", "--activate"}); code != 0 {
		t.Fatalf("profiles add failed: stderr=%s", stderr.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"raycast-key", "MacBook Air"}); code != 0 {
		t.Fatalf("raycast-key failed: code=%d stderr=%s", code, stderr.String())
	}
	output := out.String()
	if !strings.Contains(output, `Created Raycast installation "MacBook Air"`) || !strings.Contains(output, "Repository: https://github.com/amxv/agentbox.git") || !strings.Contains(output, "Agentbox URL: "+server.URL) || !strings.Contains(output, "Agentbox API Key: ") || !strings.Contains(output, "Browse Threads") {
		t.Fatalf("raycast-key output = %s", output)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"raycast-key", "Studio Mac", "--json"}); code != 0 {
		t.Fatalf("second raycast-key failed: code=%d stderr=%s", code, stderr.String())
	}
	var second struct {
		Credential remoteAPIKey       `json:"credential"`
		Setup      remoteRaycastSetup `json:"raycast_setup"`
	}
	if err := json.Unmarshal(out.Bytes(), &second); err != nil {
		t.Fatalf("second raycast output is not JSON: %v output=%s", err, out.String())
	}
	if second.Credential.ID == "" || second.Credential.Name != "Studio Mac" || second.Credential.Purpose != "raycast" || second.Credential.Secret == "" || second.Setup.APIKey != second.Credential.Secret || second.Setup.BaseURL != server.URL {
		t.Fatalf("second Raycast installation=%#v", second)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"keys", "create", "raycast", "--json"}); code == 0 || !strings.Contains(stderr.String(), "raycast-key <installation-label>") {
		t.Fatalf("ambiguous keys create raycast was not rejected: code=%d stdout=%s stderr=%s", code, out.String(), stderr.String())
	}
}

func TestCLIDeployVercelPrintsGuideWithoutMutating(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())

	called := false
	fake := func(name string, args []string, stdin string, _ map[string]string) (string, string, error) {
		called = true
		return "", "", nil
	}

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{
		Stdout:      &out,
		Stderr:      &stderr,
		Stdin:       bytes.NewReader(nil),
		RunExternal: fake,
	}

	args := []string{"deploy", "vercel"}
	if code := runner.Run(args); code != 0 {
		t.Fatalf("deploy vercel failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}
	output := out.String()
	if !strings.Contains(output, "Vercel deployment guide:") || !strings.Contains(output, "vercel env add AGENTBOX_APP_PUBLIC_URL production") || !strings.Contains(output, "agentbox owner setup-token --base-url") {
		t.Fatalf("deploy output = %s", output)
	}
	if called {
		t.Fatal("deploy vercel should not run external commands")
	}
}

func TestCLIAdminKeyManagementIsDisabled(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}

	if code := runner.Run([]string{"keys", "create", "builder", "--base-url", server.URL, "--admin-key", "adm"}); code == 0 {
		t.Fatalf("removed admin key creation unexpectedly succeeded: stdout=%s", out.String())
	}
	if !strings.Contains(stderr.String(), "--admin-key and --base-url are no longer supported") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestCLIOwnerSetupTokenPrintsBrowserLinkWithoutDeploymentSecret(t *testing.T) {
	repo := &db.MemoryRepository{}
	server := httptest.NewServer(httpapi.NewServer(config.Config{AdminKey: "deployment-secret"}, service.New(repo, &assets.FakeStore{})))
	t.Cleanup(server.Close)

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	if code := runner.Run([]string{"owner", "setup-token", "--base-url", server.URL, "--admin-key", "deployment-secret", "--expires", "15m"}); code != 0 {
		t.Fatalf("owner setup-token failed: code=%d stderr=%s", code, stderr.String())
	}
	output := out.String()
	if !strings.Contains(output, "Issued owner bootstrap token.") || !strings.Contains(output, server.URL+"/owner/setup?token=agos_") {
		t.Fatalf("owner setup-token output=%s", output)
	}
	if strings.Contains(output, "deployment-secret") {
		t.Fatalf("deployment secret leaked in CLI output: %s", output)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"owner", "setup-token", "--base-url", server.URL, "--admin-key", "deployment-secret", "--expires", "25h"}); code == 0 {
		t.Fatalf("oversized setup token expiry unexpectedly succeeded: %s", out.String())
	}
	if !strings.Contains(stderr.String(), "no more than 24h") {
		t.Fatalf("oversized expiry stderr=%s", stderr.String())
	}
}

func TestCLIKeysListAndRevokeUseUserProfile(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	server := newTestServer(t)
	defer server.Close()
	if _, err := profiles.SaveProfile(profiles.Profile{
		Name:     "user",
		BaseURL:  server.URL,
		APIKey:   "dev-key",
		KeyName:  "dev",
		AuthType: "api_key",
	}, true); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}

	if code := runner.Run([]string{"--profile", "user", "keys", "create", "user-managed", "--json"}); code != 0 {
		t.Fatalf("profile keys create failed: code=%d stderr=%s", code, stderr.String())
	}
	var created remoteAPIKey
	if err := json.Unmarshal(out.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("create output is not a credential: err=%v output=%s", err, out.String())
	}
	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"--profile", "user", "keys", "list", "--json"}); code != 0 {
		t.Fatalf("profile keys list failed: code=%d stderr=%s", code, stderr.String())
	}
	var listed struct {
		Credentials []remoteAPIKey `json:"credentials"`
	}
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil {
		t.Fatalf("list output is not JSON: %v output=%s", err, out.String())
	}
	found := false
	for _, key := range listed.Credentials {
		if key.Name == "user-managed" {
			found = true
			if key.UserID != "usr_seed" || key.ID != created.ID || key.Purpose != "custom" || key.RevokedAt != nil {
				t.Fatalf("user-managed key user_id=%q", key.UserID)
			}
		}
	}
	if !found {
		t.Fatalf("user-managed key missing from user list: %#v", listed.Credentials)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"--profile", "user", "keys", "rotate", created.ID, "--json"}); code != 0 {
		t.Fatalf("profile keys rotate failed: code=%d stderr=%s", code, stderr.String())
	}
	var rotated struct {
		Credential remoteAPIKey `json:"credential"`
	}
	if err := json.Unmarshal(out.Bytes(), &rotated); err != nil || rotated.Credential.ID != created.ID || rotated.Credential.Secret == "" || rotated.Credential.Secret == created.Secret {
		t.Fatalf("rotate output invalid: err=%v output=%s", err, out.String())
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"--profile", "user", "keys", "revoke", created.ID, "--json"}); code != 0 {
		t.Fatalf("profile keys revoke failed: code=%d stderr=%s", code, stderr.String())
	}
	var revoked struct {
		Revoked string `json:"revoked"`
	}
	if err := json.Unmarshal(out.Bytes(), &revoked); err != nil {
		t.Fatalf("revoke output is not JSON: %v output=%s", err, out.String())
	}
	if revoked.Revoked != created.ID {
		t.Fatalf("revoked payload = %#v", revoked)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"--profile", "user", "keys", "list", "--limit", "100", "--json"}); code != 0 {
		t.Fatalf("post-revoke list failed: code=%d stderr=%s", code, stderr.String())
	}
	var history remoteCredentialPage
	if err := json.Unmarshal(out.Bytes(), &history); err != nil {
		t.Fatalf("history output is not JSON: %v output=%s", err, out.String())
	}
	var revokedHistory bool
	for _, credential := range history.Credentials {
		if credential.ID == created.ID {
			revokedHistory = credential.RevokedAt != nil
		}
	}
	if !revokedHistory {
		t.Fatalf("revoked credential disappeared from CLI history: %#v", history.Credentials)
	}
}

func TestCLILoginSavesUserProfile(t *testing.T) {
	t.Setenv("AGENTBOX_CONFIG_DIR", t.TempDir())
	passwordHash, err := authpkg.HashPassword("secret-password")
	if err != nil {
		t.Fatal(err)
	}
	user := types.User{
		ID:           "usr_acme",
		Email:        "admin@example.com",
		DisplayName:  "Acme Admin",
		PasswordHash: &passwordHash,
	}
	repo := &db.MemoryRepository{
		Users: []types.User{user},
	}
	svc := service.New(repo, &assets.FakeStore{})
	apiServer := httpapi.NewServer(config.Config{SessionCookieName: config.DefaultSessionCookieName}, svc)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/login/cli" {
			state := req.URL.Query().Get("state")
			redirectURI := req.URL.Query().Get("redirect_uri")
			if name := req.URL.Query().Get("key_name"); name != "cli-test" {
				t.Errorf("the browser was asked to approve %q", name)
			}
			result, err := svc.AuthorizeCLILogin(req.Context(), types.AuthContext{
				UserID:      user.ID,
				SubjectType: types.AuthSubjectUserSession,
				ActorID:     "sess_browser",
				ActorName:   "Web dashboard",
				SessionID:   "sess_browser",
			}, state, redirectURI)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			target, err := url.Parse(result.RedirectURI)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			query := target.Query()
			query.Set("code", result.Code)
			query.Set("state", state)
			target.RawQuery = query.Encode()
			http.Redirect(w, req, target.String(), http.StatusFound)
			return
		}
		apiServer.ServeHTTP(w, req)
	}))
	defer server.Close()

	var out bytes.Buffer
	var stderr bytes.Buffer
	runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
	runner.RunExternal = func(name string, args []string, stdin string, env map[string]string) (string, string, error) {
		if len(args) == 0 {
			t.Fatalf("browser command %s missing URL", name)
		}
		res, err := server.Client().Get(args[len(args)-1])
		if err != nil {
			return "", "", err
		}
		_ = res.Body.Close()
		return "", "", nil
	}
	if code := runner.Run([]string{"login", "--base-url", server.URL, "--profile-name", "acme-prod", "--key-name", "cli-test"}); code != 0 {
		t.Fatalf("login failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}
	resolved, err := profiles.Resolve("acme-prod")
	if err != nil {
		t.Fatal(err)
	}
	if resolved == nil || resolved.BaseURL != server.URL || resolved.APIKey == "" || resolved.UserID != user.ID || resolved.KeyName != "cli-test" || resolved.AuthType != "api_key" {
		t.Fatalf("resolved profile = %#v", resolved)
	}

	out.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"--profile", "acme-prod", "list", "--json"}); code != 0 {
		t.Fatalf("list after login failed: code=%d stderr=%s stdout=%s", code, stderr.String(), out.String())
	}
}

func TestWindowsBrowserOpenUsesShellSafeRundll32Arguments(t *testing.T) {
	var gotName string
	var gotArgs []string
	runner := &Runner{RunExternal: func(name string, args []string, stdin string, env map[string]string) (string, string, error) {
		gotName = name
		gotArgs = append([]string(nil), args...)
		return "", "", nil
	}}
	const loginURL = "https://agentbox.example/login/cli?state=a&redirect_uri=http%3A%2F%2F127.0.0.1%3A1234%2Fcallback"
	if err := runner.openBrowserForOS("windows", loginURL); err != nil {
		t.Fatal(err)
	}
	if gotName != "rundll32" {
		t.Fatalf("windows browser command = %q", gotName)
	}
	if len(gotArgs) != 2 || gotArgs[0] != "url.dll,FileProtocolHandler" || gotArgs[1] != loginURL {
		t.Fatalf("windows browser args = %#v", gotArgs)
	}
}

func TestShouldReadStdinForPipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	if !shouldReadStdin(reader) {
		t.Fatal("expected pipe stdin to be readable")
	}
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	repo := &db.MemoryRepository{}
	authContext := types.AuthContext{UserID: "usr_seed", SubjectType: types.AuthSubjectUserSession, ActorName: "seed"}
	repo.Users = append(repo.Users, types.User{ID: authContext.UserID, Email: "seed@example.com", DisplayName: "Seed"})
	svc := service.New(repo, &assets.FakeStore{})
	if _, err := svc.CreateAPIKeyWithScopes(t.Context(), authContext, "dev", []string{"threads:read", "threads:write", "assets:read", "assets:write", "mcp:use", "keys:read", "keys:write"}); err != nil {
		t.Fatal(err)
	}
	repo.APIKeys[0].Key = "dev-key"
	repo.APIKeys[0].TokenHash = dbHashForTest("dev-key")
	fake := &assets.FakeStore{}
	svc = service.New(repo, fake)
	thread, err := svc.CreateThread(t.Context(), authContext, "Seed")
	if err != nil {
		t.Fatal(err)
	}
	textType := "text/plain"
	if _, err := repo.PostMessage(t.Context(), authContext.UserID, thread.ID, authContext, "seed asset", nil, []types.NewAsset{{
		StorageKey: "agentbox/usr_seed/seed/message/seed.txt",
		FileName:   "seed.txt",
		MimeType:   &textType,
		SizeBytes:  int64(len("seed bytes")),
	}}); err != nil {
		t.Fatal(err)
	}
	fake.PutAssetObject("agentbox/usr_seed/seed/message/seed.txt", int64(len("seed bytes")), &textType)
	return httptest.NewServer(httpapi.NewServer(config.Config{AdminKey: "adm"}, svc))
}
