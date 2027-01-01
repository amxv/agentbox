package httpapi

import (
	"net/http"
	"strings"

	"agentbox/internal/agentbox/oauth"
)

// oauthSession returns the dashboard user approving an OAuth connection.
func (s *Server) oauthSession(r *http.Request) (*oauth.Session, error) {
	secret := s.sessionSecretFromRequest(r)
	if secret == "" {
		return nil, nil
	}
	authContext, err := s.service.AuthenticateSession(r.Context(), secret)
	if err != nil || authContext == nil {
		return nil, err
	}
	return &oauth.Session{Secret: secret, UserID: authContext.UserID, DisplayName: authContext.UserDisplayName}, nil
}

// mcpUnauthorized answers an MCP request without valid credentials with the
// RFC 9728 challenge that starts an assistant's OAuth sign-in.
func (s *Server) mcpUnauthorized(w http.ResponseWriter, invalidToken bool) {
	if challenge := s.oauth.Challenge(invalidToken); challenge != "" {
		w.Header().Set("WWW-Authenticate", challenge)
		w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate")
	}
	writeError(w, http.StatusUnauthorized, "Unauthorized")
}

// oauthGrants lists the assistants the signed-in user has connected.
func (s *Server) oauthGrants(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, http.MethodGet) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	grants, err := s.service.ListOAuthGrants(r.Context(), *authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	mcpURL := ""
	if s.oauth.Enabled() {
		mcpURL = s.oauth.Resource()
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": grants, "mcp_url": mcpURL})
}

// renameOAuthGrant changes what the signed-in user calls a connected assistant.
func (s *Server) renameOAuthGrant(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var input renameInput
	if err := parseJSONStrict(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	grant, err := s.service.RenameOAuthGrant(r.Context(), *authContext, r.PathValue("grant_id"), input.Name)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grant": grant})
}

// oauthGrant revokes one connected assistant: DELETE /api/oauth/grants/{id}.
func (s *Server) oauthGrant(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, http.MethodDelete) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	grantID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/oauth/grants/"), "/")
	if grantID == "" || strings.Contains(grantID, "/") {
		http.NotFound(w, r)
		return
	}
	if err := s.service.RevokeOAuthGrant(r.Context(), *authContext, grantID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}
