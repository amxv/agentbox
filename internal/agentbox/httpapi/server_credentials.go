package httpapi

import (
	"net/http"
	"strings"

	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !canReadKeys(*authContext) {
		writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "Browser session or keys:read scope is required.")
		return
	}
	pageRequest, err := ownerPageRequest(r)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	page, err := s.service.ListAPIKeysPage(r.Context(), *authContext, pageRequest)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	credentials := apiKeyResponses(page.Credentials)
	writeJSON(w, http.StatusOK, map[string]any{"credentials": credentials, "keys": credentials, "page": page.Page})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !canManageKeys(*authContext) {
		writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "Browser session or keys:write scope is required.")
		return
	}
	var input struct {
		Name    string   `json:"name"`
		Purpose string   `json:"purpose"`
		Scopes  []string `json:"scopes"`
	}
	if err := parseJSON(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	if strings.EqualFold(strings.TrimSpace(input.Purpose), "raycast") {
		writeCodedError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Use the dedicated Raycast installation flow so purpose and scopes are fixed safely.")
		return
	}
	scopes := input.Scopes
	if len(scopes) == 0 {
		scopes = service.ConnectorAPIKeyScopes(input.Purpose)
	}
	key, err := s.service.CreateAPIKeyWithPurposeAndScopes(r.Context(), *authContext, input.Name, input.Purpose, scopes)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key": apiKeyResponse(key),
	})
}

func (s *Server) createRaycastInstallation(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireKeyManager(w, r)
	if !ok {
		return
	}
	var input struct {
		Label string `json:"label"`
	}
	if err := parseJSONStrict(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	result, err := s.service.CreateRaycastInstallation(r.Context(), *authContext, input.Label, s.requestBaseURL(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"credential":    apiKeyResponse(result.Credential),
		"raycast_setup": result.Setup,
	})
}

func (s *Server) onboarding(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !method(w, r, http.MethodGet) {
		return
	}
	state, err := s.service.GetOnboardingState(r.Context(), *authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"onboarding": state})
}

func (s *Server) onboardingSkip(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !method(w, r, http.MethodPost) {
		return
	}
	state, err := s.service.DismissOnboarding(r.Context(), *authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"onboarding": state})
}

func (s *Server) onboardingConnector(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !method(w, r, http.MethodPost) {
		return
	}
	connector := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/onboarding/connectors/"), "/")
	if connector == "" || strings.Contains(connector, "/") {
		http.NotFound(w, r)
		return
	}
	var input struct {
		Rotate bool `json:"rotate"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := parseJSON(w, r, &input); err != nil {
			writeServiceError(w, r, err)
			return
		}
	}
	result, err := s.service.CreateOnboardingConnection(r.Context(), *authContext, connector, s.requestBaseURL(r), input.Rotate)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	response := map[string]any{
		"connector":       result.Connector,
		"onboarding":      result.State,
		"mcp_url":         result.MCPURL,
		"profile_command": result.ProfileCommand,
		"setup_prompt":    result.SetupPrompt,
		"raycast_setup":   result.RaycastSetup,
		"instructions":    result.Instructions,
	}
	if result.Credential != nil {
		response["credential"] = apiKeyResponse(*result.Credential)
	}
	writeJSON(w, http.StatusCreated, response)
}

func (s *Server) keySetup(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireKeyManager(w, r)
	if !ok {
		return
	}
	setup, err := s.service.RaycastInstallationSetup(r.Context(), *authContext, r.PathValue("credential_id"), s.requestBaseURL(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"raycast_setup": setup})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireKeyManager(w, r)
	if !ok {
		return
	}
	credentialID := r.PathValue("credential_id")
	if err := s.service.RevokeAPIKeyByID(r.Context(), *authContext, credentialID); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": credentialID})
}

type renameInput struct {
	Name string `json:"name"`
}

func (s *Server) renameKey(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireKeyManager(w, r)
	if !ok {
		return
	}
	var input renameInput
	if err := parseJSONStrict(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	renamed, err := s.service.RenameAPIKeyByID(r.Context(), *authContext, r.PathValue("credential_id"), input.Name)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credential": apiKeyResponse(renamed)})
}

func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireKeyManager(w, r)
	if !ok {
		return
	}
	rotated, setup, err := s.service.RotateAPIKeyByID(r.Context(), *authContext, r.PathValue("credential_id"), s.requestBaseURL(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credential": apiKeyResponse(rotated), "raycast_setup": setup})
}

func (s *Server) requireKeyManager(w http.ResponseWriter, r *http.Request) (*types.AuthContext, bool) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return nil, false
	}
	if !canManageKeys(*authContext) {
		writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "Browser session or keys:write scope is required.")
		return nil, false
	}
	return authContext, true
}
