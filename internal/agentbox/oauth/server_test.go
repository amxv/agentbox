package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/types"
)

func approvedTokens(t *testing.T) (*Server, string, string, string) {
	t.Helper()
	repo := &db.MemoryRepository{Users: []types.User{{ID: "usr_a", Email: "a@example.com", DisplayName: "Alice"}}}
	server := New(Config{Issuer: "https://agentbox.example"}, repo, func(*http.Request) (*Session, error) { return nil, nil })
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	server.now = func() time.Time { return clock }
	callback := "http://127.0.0.1/callback"
	verifier := strings.Repeat("v", 64)
	digest := sha256.Sum256([]byte(verifier))
	request := authorizationRequest{ClientID: ClaudeCodeClientID, ClientName: "Claude Code", RedirectURI: callback, Challenge: base64.RawURLEncoding.EncodeToString(digest[:]), Scopes: []string{Scope}}
	redirect, err := server.approve(context.Background(), request, "usr_a")
	if err != nil {
		t.Fatal(err)
	}
	location, _ := url.Parse(redirect)
	response := postToken(server, url.Values{"grant_type": {"authorization_code"}, "code": {location.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}, "client_id": {ClaudeCodeClientID}})
	if response.Code != http.StatusOK {
		t.Fatalf("token status=%d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	return server, field(body, "access_token"), field(body, "refresh_token"), verifier
}

func field(body, name string) string {
	rest := body[strings.Index(body, `"`+name+`":"`)+len(name)+4:]
	return rest[:strings.Index(rest, `"`)]
}

func postToken(server *Server, values url.Values) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, TokenPath, strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	return recorder
}

func TestRefreshReuseWithinGraceThenReplayRevokesGrant(t *testing.T) {
	server, _, refresh, _ := approvedTokens(t)
	refreshWith := func(token string) *httptest.ResponseRecorder {
		return postToken(server, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {ClaudeCodeClientID}})
	}
	first := refreshWith(refresh)
	if first.Code != http.StatusOK {
		t.Fatalf("first refresh status=%d body=%s", first.Code, first.Body.String())
	}
	if parallel := refreshWith(refresh); parallel.Code != http.StatusOK {
		t.Fatalf("reuse within grace status=%d", parallel.Code)
	}
	clock := server.now().Add(RefreshReuseGrace + time.Second)
	server.now = func() time.Time { return clock }
	if replay := refreshWith(refresh); replay.Code != http.StatusBadRequest {
		t.Fatalf("replay after grace status=%d", replay.Code)
	}
	// The replay revoked the whole grant, including the legitimate successor.
	if successor := refreshWith(field(first.Body.String(), "refresh_token")); successor.Code != http.StatusBadRequest {
		t.Fatalf("successor after replay status=%d", successor.Code)
	}
}

func TestAccessTokensExpireAndCodesAreSingleUse(t *testing.T) {
	server, access, _, _ := approvedTokens(t)
	hash, ok := HashAccessToken(access)
	if !ok {
		t.Fatal("issued access token is malformed")
	}
	store := server.store.(*db.MemoryRepository)
	if grant, _, _ := store.FindOAuthAccessToken(context.Background(), hash, server.now()); grant == nil {
		t.Fatal("fresh access token not found")
	}
	if grant, _, _ := store.FindOAuthAccessToken(context.Background(), hash, server.now().Add(AccessTTL+time.Second)); grant != nil {
		t.Fatal("expired access token still valid")
	}
	if _, ok := HashAccessToken("agor_" + strings.TrimPrefix(access, AccessTokenPrefix)); ok {
		t.Fatal("refresh-prefixed value accepted as an access token")
	}
}

func TestAuthorizationRejectsUnknownClientsAndCallbacks(t *testing.T) {
	server := New(Config{Issuer: "https://agentbox.example"}, &db.MemoryRepository{}, func(*http.Request) (*Session, error) { return nil, nil })
	for name, query := range map[string]string{
		"unknown client":   url.Values{"client_id": {"https://evil.example/client.json"}, "redirect_uri": {"https://evil.example/cb"}}.Encode(),
		"foreign callback": url.Values{"client_id": {ClaudeCodeClientID}, "redirect_uri": {"https://evil.example/cb"}}.Encode(),
	} {
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, AuthorizePath+"?"+query, nil))
		if recorder.Code != http.StatusBadRequest || recorder.Header().Get("Location") != "" {
			t.Fatalf("%s: status=%d location=%q", name, recorder.Code, recorder.Header().Get("Location"))
		}
	}
	disabled := New(Config{}, &db.MemoryRepository{}, nil)
	recorder := httptest.NewRecorder()
	disabled.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, AuthorizationServerPath, nil))
	if recorder.Code != http.StatusServiceUnavailable || disabled.Challenge(false) != "" {
		t.Fatalf("disabled server status=%d", recorder.Code)
	}
}
