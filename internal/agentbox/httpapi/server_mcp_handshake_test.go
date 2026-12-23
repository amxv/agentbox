package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/oauth"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

const (
	mcpInitializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	mcpListThreads    = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_threads","arguments":{}}}`
	mcpToolsList      = `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`
)

// noDatabase panics on every repository call.
type noDatabase struct{ service.Repository }

func storedHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func (e *oauthTestEnv) mcp(server *Server, token, method, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/api/mcp", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	return recorder
}

// grant stores an approved connection whose first tokens are the given values,
// as a deployment before signed tokens would have.
func (e *oauthTestEnv) grant(id, resource, access, refresh string, accessTTL time.Duration) {
	e.t.Helper()
	now := time.Now().UTC()
	ctx := context.Background()
	grant := types.OAuthGrant{ID: id, UserID: "usr_a", ClientID: oauth.ClaudeCodeClientID, ClientName: "Claude Code", Resource: resource, Scopes: []string{oauth.Scope}, CreatedAt: now, ExpiresAt: now.Add(oauth.RefreshTTL)}
	code := types.OAuthCode{Hash: "code-" + id, GrantID: id, ClientID: grant.ClientID, Resource: resource, Scopes: grant.Scopes, ExpiresAt: now.Add(time.Minute)}
	if err := e.repo.CreateOAuthGrant(ctx, grant, code); err != nil {
		e.t.Fatal(err)
	}
	pair := types.OAuthTokenPair{AccessHash: storedHash(access), AccessExpiresAt: now.Add(accessTTL), RefreshHash: storedHash(refresh), RefreshExpiresAt: now.Add(oauth.RefreshTTL)}
	if err := e.repo.RedeemOAuthCode(ctx, code.Hash, pair, now); err != nil {
		e.t.Fatal(err)
	}
}

func (e *oauthTestEnv) refresh(token string) (access, next string) {
	e.t.Helper()
	response := e.form("/api/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {oauth.ClaudeCodeClientID}}, nil)
	if response.Code != http.StatusOK {
		e.t.Fatalf("refresh status=%d body=%s", response.Code, response.Body)
	}
	tokens := decodeJSON[map[string]any](e.t, response)
	if tokens["expires_in"] != float64(8*60*60) {
		e.t.Fatalf("expires_in = %v", tokens["expires_in"])
	}
	return tokens["access_token"].(string), tokens["refresh_token"].(string)
}

// connected returns a signed access token of a new grant.
func (e *oauthTestEnv) connected(id string) string {
	refresh := oauth.RefreshTokenPrefix + strings.Repeat("A", 43-len(id)-1) + strings.ReplaceAll(id, "_", "-") + "A"
	e.grant(id, oauthTestIssuer+"/api/mcp", "unused-"+id, refresh, time.Hour)
	access, _ := e.refresh(refresh)
	return access
}

func (e *oauthTestEnv) expect(name, token, body string, status int) {
	e.t.Helper()
	response := e.mcp(e.server, token, http.MethodPost, body)
	if response.Code != status {
		e.t.Fatalf("%s: status=%d want %d body=%s", name, response.Code, status, response.Body)
	}
	if status == http.StatusUnauthorized && !strings.Contains(response.Header().Get("WWW-Authenticate"), `error="invalid_token"`) {
		e.t.Fatalf("%s: challenge=%q", name, response.Header().Get("WWW-Authenticate"))
	}
}

func TestMCPHandshakeMakesNoDatabaseQueryAndToolCallsDo(t *testing.T) {
	env := newOAuthTestEnv(t)
	access := env.connected("oag_a")
	offline := NewServer(env.cfg, service.New(noDatabase{}, nil))
	for _, step := range []struct {
		name, method, body string
		status             int
		contains           string
	}{
		{"initialize", http.MethodPost, mcpInitializeBody, http.StatusOK, `"serverInfo"`},
		{"initialized", http.MethodPost, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, http.StatusAccepted, ""},
		{"ping", http.MethodPost, `{"jsonrpc":"2.0","id":2,"method":"ping"}`, http.StatusOK, `"result"`},
		{"tools/list", http.MethodPost, mcpToolsList, http.StatusOK, `"list_threads"`},
		{"stream probe", http.MethodGet, "", http.StatusMethodNotAllowed, ""},
		{"head probe", http.MethodHead, "", http.StatusMethodNotAllowed, ""},
	} {
		response := env.mcp(offline, access, step.method, step.body)
		if response.Code != step.status || !strings.Contains(response.Body.String(), step.contains) {
			t.Fatalf("%s: status=%d body=%s", step.name, response.Code, response.Body)
		}
	}
	for name, body := range map[string]string{"tools/call": mcpListThreads, "batched tools/call": "[" + mcpToolsList + "," + mcpListThreads + "]"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s was answered without the database", name)
				}
			}()
			env.mcp(offline, access, http.MethodPost, body)
		}()
	}
	env.expect("tools/call with the database", access, mcpListThreads, http.StatusOK)
}

func TestMCPToolCallsStopAtOnceWhenAccessEnds(t *testing.T) {
	env := newOAuthTestEnv(t)
	revoked, kept := env.connected("oag_a"), env.connected("oag_b")
	if ok, err := env.repo.RevokeOAuthGrant(context.Background(), "usr_a", "oag_a"); err != nil || !ok {
		t.Fatalf("revoke ok=%v err=%v", ok, err)
	}
	env.expect("revoked tools/call", revoked, mcpListThreads, http.StatusUnauthorized)
	env.expect("batch with a revoked tools/call", revoked, "["+mcpToolsList+","+mcpListThreads+"]", http.StatusUnauthorized)
	env.expect("another grant", kept, mcpListThreads, http.StatusOK)
	// The one thing a revoked app keeps until its token expires.
	env.expect("revoked tools/list", revoked, mcpToolsList, http.StatusOK)

	if _, err := env.repo.SetUserDisabled(context.Background(), "usr_a", true); err != nil {
		t.Fatal(err)
	}
	env.expect("disabled user tools/call", kept, mcpListThreads, http.StatusUnauthorized)
}

func TestOAuthRevocationEndpointAcceptsSignedAccessTokens(t *testing.T) {
	env := newOAuthTestEnv(t)
	access := env.connected("oag_a")
	if response := env.form("/api/oauth/revoke", url.Values{"token": {access}, "client_id": {oauth.ClaudeCodeClientID}}, nil); response.Code != http.StatusOK {
		t.Fatalf("revoke status=%d", response.Code)
	}
	env.expect("revoked by its client", access, mcpListThreads, http.StatusUnauthorized)
}

func TestMCPRejectsForgedAndForeignTokensOnEveryPath(t *testing.T) {
	env := newOAuthTestEnv(t)
	access := env.connected("oag_a")
	last := "A"
	if strings.HasSuffix(access, "A") {
		last = "B"
	}
	sign := func(change func(*config.Config)) string {
		other := newOAuthTestEnv(t)
		change(&other.cfg)
		other.server = NewServer(other.cfg, other.svc)
		other.grant("oag_x", other.server.oauth.Resource(), "x", oauth.RefreshTokenPrefix+strings.Repeat("A", 43), time.Hour)
		token, _ := other.refresh(oauth.RefreshTokenPrefix + strings.Repeat("A", 43))
		return token
	}
	// Stored in this database, but issued for another resource.
	foreign := oauth.AccessTokenPrefix + strings.Repeat("B", 43)
	env.grant("oag_foreign", "https://other.example/api/mcp", foreign, "r", time.Hour)
	for name, token := range map[string]string{
		"unknown":        oauth.AccessTokenPrefix + strings.Repeat("A", 96),
		"altered":        access[:len(access)-1] + last,
		"truncated":      access[:len(access)-4],
		"oversized":      access + strings.Repeat("A", 4096),
		"wrong key":      sign(func(c *config.Config) { c.R2SecretAccessKey = "another-secret" }),
		"wrong issuer":   sign(func(c *config.Config) { c.AppPublicURL = "https://other.example" }),
		"wrong audience": foreign,
	} {
		env.expect(name+" initialize", token, mcpInitializeBody, http.StatusUnauthorized)
		env.expect(name+" tools/list", token, mcpToolsList, http.StatusUnauthorized)
		env.expect(name+" tools/call", token, mcpListThreads, http.StatusUnauthorized)
	}
	// An access token is only for the MCP endpoint.
	rest := httptest.NewRequest(http.MethodGet, "/api/threads", nil)
	rest.Header.Set("Authorization", "Bearer "+access)
	if response := env.do(rest); response.Code != http.StatusUnauthorized {
		t.Fatalf("REST with an access token status=%d", response.Code)
	}
}

func TestMCPRejectsExpiredTokensOnEveryPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newOAuthTestEnv(t)
		access := env.connected("oag_a")
		time.Sleep(oauth.AccessTTL - time.Second)
		env.expect("last second tools/call", access, mcpListThreads, http.StatusOK)
		time.Sleep(time.Second)
		env.expect("expired initialize", access, mcpInitializeBody, http.StatusUnauthorized)
		env.expect("expired tools/list", access, mcpToolsList, http.StatusUnauthorized)
		env.expect("expired tools/call", access, mcpListThreads, http.StatusUnauthorized)
	})
}

// Connections made before a deployment that starts signing, or that changes
// the signing key, must not be asked to sign in again.
func TestConnectionsSurviveTheMoveToSignedTokens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newOAuthTestEnv(t)
		access, refresh := oauth.AccessTokenPrefix+strings.Repeat("A", 43), oauth.RefreshTokenPrefix+strings.Repeat("A", 43)
		env.grant("oag_old", oauthTestIssuer+"/api/mcp", access, refresh, time.Hour)
		env.expect("earlier token initialize", access, mcpInitializeBody, http.StatusOK)
		env.expect("earlier token tools/call", access, mcpListThreads, http.StatusOK)

		signed, _ := env.refresh(refresh)
		env.expect("refreshed tools/call", signed, mcpListThreads, http.StatusOK)

		time.Sleep(time.Hour)
		env.expect("earlier token after its hour", access, mcpInitializeBody, http.StatusUnauthorized)

		env.cfg.R2SecretAccessKey = "rotated-secret"
		env.server = NewServer(env.cfg, env.svc)
		env.expect("initialize after key rotation", signed, mcpInitializeBody, http.StatusOK)
		env.expect("tools/call after key rotation", signed, mcpListThreads, http.StatusOK)
	})
}
