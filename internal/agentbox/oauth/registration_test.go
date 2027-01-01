package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
)

func TestRegistrationAcceptsTheCallbacksOfKnownAssistants(t *testing.T) {
	const bot = "https://www.cursor.com/agents/mcp/oauth/callback"
	for name, test := range map[string]struct {
		redirects, registered []string
	}{
		"Gemini": {[]string{"https://oauth-redirect.googleusercontent.com/r/x"}, []string{"https://oauth-redirect.googleusercontent.com/r/x"}},
		"Grok":   {[]string{"https://grok.com/connectors-oauth-exchange-code/"}, []string{"https://grok.com/connectors-oauth-exchange-code/"}},
		// Grok Bot also names the callback of a desktop app. It is left out, not registered.
		"Grok Bot":          {[]string{"cursor://anysphere.cursor-mcp/oauth/callback", bot, "http://localhost:8787/callback"}, []string{bot, "http://localhost:8787/callback"}},
		"only a custom one": {[]string{"cursor://anysphere.cursor-mcp/oauth/callback"}, nil},
		"script":            {[]string{"javascript://grok.com/%0aalert(1)"}, nil},
		"unknown host":      {[]string{bot, "https://evil.example/cb"}, nil},
		"lookalike host":    {[]string{"https://grok.com.evil.example/cb"}, nil},
		"plain http":        {[]string{"http://grok.com/cb"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &db.MemoryRepository{}
			server := New(Config{Issuer: "https://agentbox.example"}, repo, func(*http.Request) (*Session, error) { return nil, nil })
			body, err := json.Marshal(map[string]any{"client_name": name, "redirect_uris": test.redirects, "token_endpoint_auth_method": "none"})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, RegisterPath, strings.NewReader(string(body)))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			server.ServeHTTP(response, request)
			if test.registered == nil {
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_redirect_uri") {
					t.Fatalf("status=%d body=%s", response.Code, response.Body)
				}
				return
			}
			var client struct {
				ID        string   `json:"client_id"`
				Redirects []string `json:"redirect_uris"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &client); err != nil || response.Code != http.StatusCreated || !slices.Equal(client.Redirects, test.registered) {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
			stored, err := repo.FindOAuthClient(t.Context(), client.ID, server.now())
			if err != nil || stored == nil || slices.ContainsFunc(stored.RedirectURIs, func(raw string) bool { return !strings.HasPrefix(raw, "http") }) {
				t.Fatalf("stored=%#v err=%v", stored, err)
			}
		})
	}
}
