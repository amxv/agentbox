package httpapi

import (
	"net/http"

	"agentbox/internal/agentbox/types"
)

func (s *Server) threadDisplayPreference(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireDisplayPreferenceReader(w, r)
	if !ok {
		return
	}
	preference, err := s.service.GetThreadDisplayPreference(r.Context(), *authContext, r.PathValue("thread_id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preference": preference})
}

func (s *Server) saveThreadDisplayPreference(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireDisplayPreferenceReader(w, r)
	if !ok {
		return
	}
	var preference types.ThreadDisplayPreference
	if err := parseJSONStrict(w, r, &preference); err != nil {
		writeServiceError(w, r, err)
		return
	}
	saved, err := s.service.SaveThreadDisplayPreference(r.Context(), *authContext, r.PathValue("thread_id"), preference)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preference": saved})
}

func (s *Server) requireDisplayPreferenceReader(w http.ResponseWriter, r *http.Request) (*types.AuthContext, bool) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return nil, false
	}
	if authContext.SubjectType != types.AuthSubjectUserSession {
		writeCodedError(w, http.StatusForbidden, "PERMISSION_DENIED", "Display preferences require a signed-in user session.")
		return nil, false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return authContext, true
}
