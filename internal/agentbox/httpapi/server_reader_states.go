package httpapi

import (
	"net/http"

	"agentbox/internal/agentbox/types"
)

func (s *Server) threadReaderState(w http.ResponseWriter, r *http.Request, threadID string) {
	if !method(w, r, http.MethodPatch) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var change types.ReaderStateChange
	if err := parseJSONStrict(w, r, &change); err != nil {
		writeServiceError(w, r, err)
		return
	}
	reader, err := s.service.UpdateReaderState(r.Context(), *authContext, threadID, change)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reader": reader})
}

func (s *Server) readAll(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, http.MethodPost) {
		return
	}
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if err := s.service.MarkAllThreadsRead(r.Context(), *authContext); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
