package httpapi

import (
	"net/http"
)

func (s *Server) threadActivity(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	updatedAt, err := s.service.GetThreadActivity(r.Context(), *authContext, r.PathValue("thread_id"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]any{"updated_at": updatedAt})
}
