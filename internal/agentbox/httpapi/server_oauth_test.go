package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"agentbox/internal/agentbox/assets"
	authpkg "agentbox/internal/agentbox/auth"
	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

const oauthTestIssuer = "https://agentbox.example"

type oauthTestEnv struct {
	t      *testing.T
	server *Server
	svc    *service.Service
	repo   *db.MemoryRepository
	cfg    config.Config
	cookie *http.Cookie
}

func newOAuthTestEnv(t *testing.T) *oauthTestEnv {
	t.Helper()
	repo := &db.MemoryRepository{}
	svc := service.New(repo, &assets.FakeStore{})
	passwordHash, err := authpkg.HashPassword("let-me-in")
	if err != nil {
		t.Fatal(err)
	}
	repo.Users = append(repo.Users, testUser("global", "usr_a", "a@example.com", "Alice", "member", passwordHash))
	cfg := config.Config{SessionCookieName: config.DefaultSessionCookieName, AppPublicURL: oauthTestIssuer, R2SecretAccessKey: "test-r2-secret"}
	server := NewServer(cfg, svc)
	login := httptest.NewRecorder()
	server.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"email":"a@example.com","password":"let-me-in"}`)))
	if login.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", login.Code, login.Body.String())
	}
	var cookie *http.Cookie
	for _, candidate := range login.Result().Cookies() {
		if candidate.Name == config.DefaultSessionCookieName {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	return &oauthTestEnv{t: t, server: server, svc: svc, repo: repo, cfg: cfg, cookie: cookie}
}

func (e *oauthTestEnv) do(request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	e.server.ServeHTTP(recorder, request)
	return recorder
}

func (e *oauthTestEnv) form(path string, values url.Values, configure func(*http.Request)) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if configure != nil {
		configure(request)
	}
	return e.do(request)
}

func (e *oauthTestEnv) mcpInitialize(token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	return e.do(request)
}

func decodeJSON[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
	return value
}

func TestMCPRequiresOAuthOrBearerAndAdvertisesMetadata(t *testing.T) {
	env := newOAuthTestEnv(t)
	unauthenticated := env.mcpInitialize("")
	if unauthenticated.Code != http.StatusUnauthorized || !strings.Contains(unauthenticated.Header().Get("WWW-Authenticate"), `resource_metadata="https://agentbox.example/.well-known/oauth-protected-resource/api/mcp"`) {
		t.Fatalf("challenge status=%d header=%q", unauthenticated.Code, unauthenticated.Header().Get("WWW-Authenticate"))
	}
	// Gemini probes with HEAD first and only registers after a challenge.
	head := env.do(httptest.NewRequest(http.MethodHead, "/api/mcp", nil))
	if head.Code != http.StatusUnauthorized || !strings.Contains(head.Header().Get("WWW-Authenticate"), "resource_metadata=") {
		t.Fatalf("HEAD challenge status=%d header=%q", head.Code, head.Header().Get("WWW-Authenticate"))
	}
	key, err := env.svc.CreateAPIKeyWithScopes(t.Context(), types.AuthContext{SubjectType: types.AuthSubjectUserSession, ActorName: "Alice", UserID: "usr_a"}, "local", []string{"threads:read", "mcp:use"})
	if err != nil {
		t.Fatal(err)
	}
	queryKey := httptest.NewRequest(http.MethodPost, "/api/mcp?key="+url.QueryEscape(key.Key), strings.NewReader(`{}`))
	if response := env.do(queryKey); response.Code != http.StatusUnauthorized {
		t.Fatalf("a ?key= MCP URL must be refused, got %d", response.Code)
	}
	restQueryKey := httptest.NewRequest(http.MethodGet, "/api/threads?key="+url.QueryEscape(key.Key), nil)
	if response := env.do(restQueryKey); response.Code != http.StatusUnauthorized {
		t.Fatalf("a ?key= REST request must be refused, got %d", response.Code)
	}
	if response := env.mcpInitialize(key.Key); response.Code != http.StatusOK {
		t.Fatalf("Bearer API key MCP status=%d body=%s", response.Code, response.Body.String())
	}
	if response := env.mcpInitialize("agoa_" + strings.Repeat("A", 43)); response.Code != http.StatusUnauthorized || !strings.Contains(response.Header().Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Fatalf("unknown token status=%d header=%q", response.Code, response.Header().Get("WWW-Authenticate"))
	}

	resource := decodeJSON[map[string]any](t, env.do(httptest.NewRequest(http.MethodGet, "/api/oauth/protected-resource", nil)))
	if resource["resource"] != oauthTestIssuer+"/api/mcp" || resource["authorization_servers"].([]any)[0] != oauthTestIssuer {
		t.Fatalf("protected resource metadata %#v", resource)
	}
	server := decodeJSON[map[string]any](t, env.do(httptest.NewRequest(http.MethodGet, "/api/oauth/authorization-server", nil)))
	if server["issuer"] != oauthTestIssuer || server["authorization_endpoint"] != oauthTestIssuer+"/api/oauth/authorize" || server["client_id_metadata_document_supported"] != true {
		t.Fatalf("authorization server metadata %#v", server)
	}
}

func TestMCPOAuthAuthorizationCodeFlow(t *testing.T) {
	env := newOAuthTestEnv(t)
	callback := "http://127.0.0.1:43123/callback"
	register := httptest.NewRequest(http.MethodPost, "/api/oauth/register", strings.NewReader(`{"redirect_uris":["`+callback+`"],"token_endpoint_auth_method":"none","client_name":"Test CLI"}`))
	register.Header.Set("Content-Type", "application/json")
	registered := env.do(register)
	if registered.Code != http.StatusCreated {
		t.Fatalf("register status=%d body=%s", registered.Code, registered.Body.String())
	}
	clientID := decodeJSON[map[string]any](t, registered)["client_id"].(string)

	verifier := strings.Repeat("verifier-", 6)
	digest := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {clientID}, "redirect_uri": {callback}, "response_type": {"code"}, "state": {"st"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"},
		"resource": {oauthTestIssuer + "/api/mcp"}, "scope": {"mcp"},
	}.Encode()

	anonymous := env.do(httptest.NewRequest(http.MethodGet, "/api/oauth/authorize?"+query, nil))
	if anonymous.Code != http.StatusSeeOther || anonymous.Header().Get("Location") != oauthTestIssuer+"/login?next="+url.QueryEscape("/api/oauth/authorize?"+query) {
		t.Fatalf("anonymous authorize status=%d location=%q", anonymous.Code, anonymous.Header().Get("Location"))
	}
	page := httptest.NewRequest(http.MethodGet, "/api/oauth/authorize?"+query, nil)
	page.AddCookie(env.cookie)
	consent := env.do(page)
	match := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(consent.Body.String())
	if consent.Code != http.StatusOK || match == nil || !strings.Contains(consent.Body.String(), "Allow Test CLI") {
		t.Fatalf("consent status=%d body=%s", consent.Code, consent.Body.String())
	}
	decision := func(origin, csrf string) *httptest.ResponseRecorder {
		return env.form("/api/oauth/authorize", url.Values{"request": {query}, "csrf": {csrf}, "decision": {"approve"}}, func(request *http.Request) {
			request.AddCookie(env.cookie)
			request.Header.Set("Origin", origin)
		})
	}
	if response := decision("https://evil.example", match[1]); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin approval status=%d", response.Code)
	}
	if response := decision(oauthTestIssuer, "forged"); response.Code != http.StatusForbidden {
		t.Fatalf("forged csrf status=%d", response.Code)
	}
	approved := decision(oauthTestIssuer, match[1])
	// Consent ends on this origin and hands the browser to the client with a
	// Refresh navigation, so a callback that redirects again is not blocked by
	// the consent page's CSP form-action.
	location, err := url.Parse(strings.TrimPrefix(approved.Header().Get("Refresh"), "0;url="))
	if approved.Code != http.StatusOK || approved.Header().Get("Location") != "" || !strings.HasPrefix(approved.Header().Get("Refresh"), "0;url=") || err != nil || !strings.HasPrefix(location.String(), callback+"?") || location.Query().Get("state") != "st" || location.Query().Get("iss") != oauthTestIssuer {
		t.Fatalf("approval status=%d refresh=%q", approved.Code, approved.Header().Get("Refresh"))
	}
	code := location.Query().Get("code")

	exchange := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {callback}, "client_id": {clientID}, "resource": {oauthTestIssuer + "/api/mcp"}}
	if response := env.form("/api/oauth/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {strings.Repeat("x", 50)}, "redirect_uri": {callback}, "client_id": {clientID}}, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("wrong PKCE verifier status=%d", response.Code)
	}
	issued := env.form("/api/oauth/token", exchange, nil)
	if issued.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", issued.Code, issued.Body.String())
	}
	tokens := decodeJSON[map[string]any](t, issued)
	access, refresh := tokens["access_token"].(string), tokens["refresh_token"].(string)
	if !strings.HasPrefix(access, "agoa_") || !strings.HasPrefix(refresh, "agor_") || tokens["scope"] != "mcp" {
		t.Fatalf("tokens %#v", tokens)
	}
	if response := env.mcpInitialize(access); response.Code != http.StatusOK {
		t.Fatalf("OAuth MCP status=%d body=%s", response.Code, response.Body.String())
	}

	refreshed := env.form("/api/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}, nil)
	if refreshed.Code != http.StatusOK {
		t.Fatalf("refresh status=%d body=%s", refreshed.Code, refreshed.Body.String())
	}
	next := decodeJSON[map[string]any](t, refreshed)
	if next["refresh_token"] == refresh || next["access_token"] == access {
		t.Fatalf("refresh did not rotate tokens: %#v", next)
	}
	if response := env.form("/api/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {"dcr_other"}}, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("refresh by another client status=%d", response.Code)
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/oauth/grants", nil)
	listRequest.AddCookie(env.cookie)
	listed := decodeJSON[struct {
		Grants []types.OAuthGrant `json:"grants"`
		MCPURL string             `json:"mcp_url"`
	}](t, env.do(listRequest))
	if len(listed.Grants) != 1 || listed.Grants[0].ClientName != "Test CLI" || listed.MCPURL != oauthTestIssuer+"/api/mcp" {
		t.Fatalf("grants %#v", listed)
	}
	revoke := httptest.NewRequest(http.MethodDelete, "/api/oauth/grants/"+listed.Grants[0].ID, nil)
	revoke.AddCookie(env.cookie)
	if response := env.do(revoke); response.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", response.Code, response.Body.String())
	}
	env.expect("revoked token", next["access_token"].(string), mcpListThreads, http.StatusUnauthorized)
	if response := env.form("/api/oauth/token", exchange, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("code replay status=%d", response.Code)
	}
}
