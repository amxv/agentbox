package httpapi

import (
	"net/http"

	"agentbox/internal/agentbox/types"
)

func (s *Server) pushConfig(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	publicKey, err := s.service.PushPublicKey(*authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"public_key": publicKey})
}

func (s *Server) savePushSubscription(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var input struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Label string `json:"label"`
	}
	if err := parseJSON(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	if err := s.service.SavePushSubscription(r.Context(), *authContext, types.PushSubscription{
		Endpoint: input.Endpoint,
		P256dh:   input.Keys.P256dh,
		Auth:     input.Keys.Auth,
		Label:    input.Label,
	}); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) deletePushSubscription(w http.ResponseWriter, r *http.Request) {
	authContext, endpoint, ok := s.pushEndpoint(w, r)
	if !ok {
		return
	}
	if err := s.service.DeletePushSubscription(r.Context(), *authContext, endpoint); err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) notificationSettings(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	settings, err := s.service.NotificationSettings(r.Context(), *authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) saveNotificationSettings(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var input struct {
		EveryPost *bool `json:"every_post"`
	}
	if err := parseJSON(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return
	}
	settings, err := s.service.SaveNotificationSettings(r.Context(), *authContext, input.EveryPost)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) sendTestNotification(w http.ResponseWriter, r *http.Request) {
	authContext, endpoint, ok := s.pushEndpoint(w, r)
	if !ok {
		return
	}
	devices, err := s.service.SendTestNotification(r.Context(), *authContext, endpoint)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

// pushEndpoint reads which device a request is about. It is in the body and not
// in the URL, because logs keep URLs.
func (s *Server) pushEndpoint(w http.ResponseWriter, r *http.Request) (*types.AuthContext, string, bool) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return nil, "", false
	}
	var input struct {
		Endpoint string `json:"endpoint"`
	}
	if err := parseJSON(w, r, &input); err != nil {
		writeServiceError(w, r, err)
		return nil, "", false
	}
	return authContext, input.Endpoint, true
}

func (s *Server) pendingPosts(w http.ResponseWriter, r *http.Request) {
	authContext, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	pending, err := s.service.PendingPosts(r.Context(), *authContext)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pending)
}
