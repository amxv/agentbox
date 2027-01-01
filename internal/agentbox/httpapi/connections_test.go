package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

func (e *oauthTestEnv) asUser(method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(e.cookie)
	return e.do(request)
}

func (e *oauthTestEnv) expectJSON(name string, response *httptest.ResponseRecorder, status int) map[string]any {
	e.t.Helper()
	if response.Code != status {
		e.t.Fatalf("%s: status=%d want %d body=%s", name, response.Code, status, response.Body)
	}
	return decodeJSON[map[string]any](e.t, response)
}

// Signing in from a terminal is no onboarding step. The dashboard tells that a
// computer is connected from its key, which has to be in the list with its
// purpose for as long as it works, and be marked once it doesn't.
func TestKeyFromCLILoginIsListedUntilItIsRevoked(t *testing.T) {
	env := newOAuthTestEnv(t)
	authorized := env.expectJSON("authorize", env.asUser(http.MethodPost, "/api/auth/cli/authorize", `{"state":"s","redirect_uri":"http://127.0.0.1:3456/callback"}`), http.StatusOK)
	exchanged := env.expectJSON("exchange", env.asUser(http.MethodPost, "/api/auth/cli/exchange", `{"code":"`+authorized["code"].(string)+`","state":"s","redirect_uri":"http://127.0.0.1:3456/callback","key_name":"cli-studio"}`), http.StatusOK)
	id := exchanged["api_key"].(map[string]any)["id"].(string)

	onboarding := env.expectJSON("onboarding", env.asUser(http.MethodGet, "/api/onboarding", ""), http.StatusOK)["onboarding"].(map[string]any)
	if steps := onboarding["steps"].([]any); len(steps) != 0 {
		t.Fatalf("a terminal sign-in made an onboarding step: %v", steps)
	}
	listed := func() map[string]any {
		keys := env.expectJSON("list", env.asUser(http.MethodGet, "/api/keys", ""), http.StatusOK)["credentials"].([]any)
		if len(keys) != 1 || keys[0].(map[string]any)["id"] != id {
			t.Fatalf("keys=%v", keys)
		}
		return keys[0].(map[string]any)
	}
	if key := listed(); key["purpose"] != "local" || key["revoked_at"] != nil {
		t.Fatalf("signed in: %v", key)
	}
	env.expectJSON("revoke", env.asUser(http.MethodDelete, "/api/keys/"+id, ""), http.StatusOK)
	if key := listed(); key["revoked_at"] == nil {
		t.Fatalf("revoked: %v", key)
	}
}

func TestSigningInAgainFromTheSameComputerWorks(t *testing.T) {
	env := newOAuthTestEnv(t)
	signIn := func(name string) string {
		authorized := env.expectJSON("authorize", env.asUser(http.MethodPost, "/api/auth/cli/authorize", `{"state":"s","redirect_uri":"http://127.0.0.1:3456/callback"}`), http.StatusOK)
		exchanged := env.expectJSON("exchange", env.asUser(http.MethodPost, "/api/auth/cli/exchange", `{"code":"`+authorized["code"].(string)+`","state":"s","redirect_uri":"http://127.0.0.1:3456/callback","key_name":"`+name+`"}`), http.StatusOK)
		return exchanged["api_key"].(map[string]any)["name"].(string)
	}
	// Two computers can have one name too, so the first key has to keep working.
	for _, want := range []string{"cli-studio", "cli-studio-2", "cli-studio-3"} {
		if got := signIn("cli-studio"); got != want {
			t.Fatalf("name=%q want %q", got, want)
		}
	}
}

func TestRenameKeyChangesOnlyItsName(t *testing.T) {
	env := newOAuthTestEnv(t)
	create := func(name string) map[string]any {
		return env.expectJSON("create "+name, env.asUser(http.MethodPost, "/api/keys", `{"name":"`+name+`"}`), http.StatusCreated)["key"].(map[string]any)
	}
	created, other := create("ci"), create("nightly")
	id, secret := created["id"].(string), created["key"].(string)
	rename := func(body string) *httptest.ResponseRecorder {
		return env.asUser(http.MethodPut, "/api/keys/"+id+"/name", body)
	}

	renamed := env.expectJSON("rename", rename(`{"name":"  Release bot "}`), http.StatusOK)["credential"].(map[string]any)
	if renamed["name"] != "Release bot" || renamed["original_name"] != "ci" {
		t.Fatalf("renamed=%v", renamed)
	}
	if _, leaked := renamed["key"]; leaked {
		t.Fatal("renaming returned the secret")
	}
	for _, field := range []string{"key_masked", "created_at", "updated_at", "last_used_at", "revoked_at", "purpose"} {
		if renamed[field] != created[field] {
			t.Fatalf("%s changed from %v to %v", field, created[field], renamed[field])
		}
	}
	me := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	me.Header.Set("Authorization", "Bearer "+secret)
	if auth := env.expectJSON("the same secret", env.do(me), http.StatusOK)["auth"].(map[string]any); auth["actor_name"] != "Release bot" {
		t.Fatalf("auth=%v", auth)
	}

	for name, test := range map[string]struct {
		body   string
		status int
	}{
		"empty":         {`{"name":"  "}`, http.StatusBadRequest},
		"too long":      {`{"name":"` + strings.Repeat("é", 121) + `"}`, http.StatusBadRequest},
		"taken":         {`{"name":"NIGHTLY"}`, http.StatusConflict},
		"unknown field": {`{"name":"ok","scopes":["keys:write"]}`, http.StatusBadRequest},
	} {
		env.expectJSON(name, rename(test.body), test.status)
	}
	env.expectJSON("longest", rename(`{"name":"`+strings.Repeat("é", 120)+`"}`), http.StatusOK)

	back := env.expectJSON("back", rename(`{"name":"ci"}`), http.StatusOK)["credential"].(map[string]any)
	if _, still := back["original_name"]; back["name"] != "ci" || still {
		t.Fatalf("back=%v", back)
	}

	// Whoever can't revoke a key can't rename it either.
	plain := httptest.NewRequest(http.MethodPut, "/api/keys/"+id+"/name", strings.NewReader(`{"name":"mine"}`))
	plain.Header.Set("Authorization", "Bearer "+other["key"].(string))
	env.expectJSON("a key without keys:write", env.do(plain), http.StatusForbidden)
	stranger := types.AuthContext{UserID: "usr_b", ActorName: "Bob", SubjectType: types.AuthSubjectUserSession, SessionID: "sess_b"}
	if _, err := env.svc.RenameAPIKeyByID(t.Context(), stranger, id, "mine"); !errors.Is(err, service.ErrAPIKeyNotFound) {
		t.Fatalf("another user: %v", err)
	}
	env.expectJSON("revoke", env.asUser(http.MethodDelete, "/api/keys/"+id, ""), http.StatusOK)
	env.expectJSON("a revoked key", rename(`{"name":"ghost"}`), http.StatusNotFound)
}

func TestReplacingTheSetupPromptKeepsTheNameOfItsKey(t *testing.T) {
	env := newOAuthTestEnv(t)
	connect := func(rotate string) map[string]any {
		return env.expectJSON("connect", env.asUser(http.MethodPost, "/api/onboarding/connectors/local", `{"rotate":`+rotate+`}`), http.StatusCreated)
	}
	id := connect("false")["credential"].(map[string]any)["id"].(string)
	env.expectJSON("rename", env.asUser(http.MethodPut, "/api/keys/"+id+"/name", `{"name":"Studio Mac"}`), http.StatusOK)
	replaced := connect("true")
	if key := replaced["credential"].(map[string]any); key["id"] != id || key["name"] != "Studio Mac" || key["original_name"] != "Local CLI" {
		t.Fatalf("replaced=%v", key)
	}
	if !strings.Contains(replaced["profile_command"].(string), "--key-name 'Studio Mac'") {
		t.Fatalf("profile command=%v", replaced["profile_command"])
	}
}

func TestRenamedAssistantKeepsItsOwnNameToo(t *testing.T) {
	env := newOAuthTestEnv(t)
	refresh := "agor_" + strings.Repeat("A", 43)
	env.grant("oag_a", oauthTestIssuer+"/api/mcp", "unused", refresh, time.Hour)
	access, _ := env.refresh(refresh)
	rename := func(body string) *httptest.ResponseRecorder {
		return env.asUser(http.MethodPut, "/api/oauth/grants/oag_a/name", body)
	}
	listed := func() map[string]any {
		return env.expectJSON("list", env.asUser(http.MethodGet, "/api/oauth/grants", ""), http.StatusOK)["grants"].([]any)[0].(map[string]any)
	}
	before := listed()

	renamed := env.expectJSON("rename", rename(`{"name":" Laptop "}`), http.StatusOK)["grant"].(map[string]any)
	if renamed["label"] != "Laptop" || renamed["client_name"] != "Claude Code" {
		t.Fatalf("renamed=%v", renamed)
	}
	for _, field := range []string{"client_id", "created_at", "expires_at", "last_used_at"} {
		if renamed[field] != before[field] {
			t.Fatalf("%s changed from %v to %v", field, before[field], renamed[field])
		}
	}
	// Posts go on under the name of the assistant.
	auth, err := env.svc.AuthenticateOAuthAccessToken(t.Context(), access, oauthTestIssuer+"/api/mcp", false)
	if err != nil || auth == nil || auth.ActorName != "Claude Code" {
		t.Fatalf("auth=%#v err=%v", auth, err)
	}

	env.expectJSON("empty", rename(`{"name":""}`), http.StatusBadRequest)
	env.expectJSON("too long", rename(`{"name":"`+strings.Repeat("a", 121)+`"}`), http.StatusBadRequest)
	stranger := types.AuthContext{UserID: "usr_b", ActorName: "Bob", SubjectType: types.AuthSubjectUserSession, SessionID: "sess_b"}
	if _, err := env.svc.RenameOAuthGrant(t.Context(), stranger, "oag_a", "mine"); err == nil {
		t.Fatal("another user renamed the grant")
	}
	if now := listed(); now["label"] != "Laptop" {
		t.Fatalf("a refused name was kept: %v", now)
	}
	back := env.expectJSON("back", rename(`{"name":"Claude Code"}`), http.StatusOK)["grant"].(map[string]any)
	if _, still := back["label"]; still {
		t.Fatalf("back=%v", back)
	}
}

func TestRenamedAssistantKeepsItsLabelWhenItRenewsAccess(t *testing.T) {
	env := newOAuthTestEnv(t)
	refresh := "agor_" + strings.Repeat("A", 43)
	env.grant("oag_a", oauthTestIssuer+"/api/mcp", "unused", refresh, time.Hour)
	env.expectJSON("rename", env.asUser(http.MethodPut, "/api/oauth/grants/oag_a/name", `{"name":"Laptop"}`), http.StatusOK)
	env.refresh(refresh)
	grant := env.expectJSON("list", env.asUser(http.MethodGet, "/api/oauth/grants", ""), http.StatusOK)["grants"].([]any)[0].(map[string]any)
	if grant["label"] != "Laptop" {
		t.Fatalf("grant=%v", grant)
	}
}

func (e *oauthTestEnv) lastUsed(id string) time.Time {
	e.t.Helper()
	grants, err := e.repo.ListOAuthGrants(context.Background(), "usr_a", time.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, grant := range grants {
		if grant.ID == id {
			return *grant.LastUsedAt
		}
	}
	e.t.Fatalf("no grant %s", id)
	return time.Time{}
}

func TestToolCallsRecordTheLastUseOfAnAssistant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newOAuthTestEnv(t)
		access := env.connected("oag_a")
		// A token that is not signed reaches the database for the handshake as well.
		unsigned := "agoa_" + strings.Repeat("B", 43)
		env.grant("oag_old", oauthTestIssuer+"/api/mcp", unsigned, "agor_"+strings.Repeat("B", 43), 8*time.Hour)
		connected := env.lastUsed("oag_a")

		time.Sleep(4 * time.Minute)
		env.expect("a call soon after", access, mcpListThreads, http.StatusOK)
		if used := env.lastUsed("oag_a"); !used.Equal(connected) {
			t.Fatalf("wrote again after 4 minutes: %v", used)
		}
		time.Sleep(time.Minute)
		for name, token := range map[string]string{"oag_a": access, "oag_old": unsigned} {
			env.expect(name+" initialize", token, mcpInitializeBody, http.StatusOK)
			env.expect(name+" tools/list", token, mcpToolsList, http.StatusOK)
			if used := env.lastUsed(name); !used.Equal(connected) {
				t.Fatalf("%s: a handshake counted as use: %v", name, used)
			}
			env.expect(name+" tools/call", token, mcpListThreads, http.StatusOK)
			if used := env.lastUsed(name); !used.Equal(time.Now()) {
				t.Fatalf("%s: last use=%v now=%v", name, used, time.Now())
			}
		}
	})
}

// cannotRecordUse fails the one write that is not worth failing a request for.
type cannotRecordUse struct{ service.Repository }

func (cannotRecordUse) MarkOAuthGrantUsed(context.Context, string, time.Time, time.Time) error {
	return errors.New("database is read-only")
}

func TestToolCallsWorkWhenTheirUseCannotBeRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newOAuthTestEnv(t)
		access := env.connected("oag_a")
		time.Sleep(time.Hour)
		server := NewServer(env.cfg, service.New(cannotRecordUse{env.repo}, nil))
		if response := env.mcp(server, access, http.MethodPost, mcpListThreads); response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body)
		}
	})
}
