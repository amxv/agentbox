package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentbox/internal/agentbox/assets"
	authpkg "agentbox/internal/agentbox/auth"
	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/push/pushtest"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

func TestNotificationsOverHTTP(t *testing.T) {
	passwordHash, err := authpkg.HashPassword("browser-password")
	if err != nil {
		t.Fatal(err)
	}
	repo := &db.MemoryRepository{Users: []types.User{testUser("", "push_owner", "owner@example.com", "Ada", "", passwordHash)}}
	svc := service.New(repo, &assets.FakeStore{})
	server := NewServer(config.Config{SessionCookieName: config.DefaultSessionCookieName}, svc)
	var cookie *http.Cookie
	call := func(key string, method string, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(method, path, strings.NewReader(string(encoded)))
		if key != "" {
			request.Header.Set("Authorization", "Bearer "+key)
		} else if cookie != nil {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		return response
	}
	want := func(response *httptest.ResponseRecorder, status int, text string) {
		t.Helper()
		if response.Code != status || !strings.Contains(response.Body.String(), text) {
			t.Errorf("got %d %s, want %d with %q", response.Code, response.Body, status, text)
		}
	}
	cookie = call("", http.MethodPost, "/api/auth/login", map[string]string{"email": "owner@example.com", "password": "browser-password"}).Result().Cookies()[0]
	want(call("", http.MethodGet, "/api/push/config", nil), http.StatusServiceUnavailable, "NOTIFICATIONS_UNAVAILABLE")

	receiver := pushtest.New(t)
	svc.SendNotificationsWith(receiver.Sender)
	want(call("", http.MethodGet, "/api/push/config", nil), http.StatusOK, receiver.Sender.PublicKey())

	phone := receiver.Device(t, "phone", nil)
	subscription := func(endpoint string) map[string]any {
		return map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": phone.P256dh, "auth": phone.Auth}, "label": "iPhone"}
	}
	want(call("", http.MethodPost, "/api/push/subscriptions", subscription("https://10.0.0.1/push")), http.StatusBadRequest, "push service")
	want(call("", http.MethodPost, "/api/push/subscriptions", subscription(phone.Endpoint)), http.StatusOK, "true")
	want(call("", http.MethodPost, "/api/push/test", map[string]string{"endpoint": phone.Endpoint}), http.StatusOK, `{"label":"iPhone","this_device":true}`)
	receiver.Take()

	session := types.AuthContext{UserID: "push_owner", SubjectType: types.AuthSubjectUserSession, SessionID: "session", ActorName: "Web dashboard"}
	key, err := svc.CreateAPIKey(t.Context(), session, "homebox")
	if err != nil {
		t.Fatal(err)
	}
	want(call(key.Key, http.MethodPost, "/api/push/subscriptions", subscription(phone.Endpoint)), http.StatusForbidden, "BROWSER_SESSION_REQUIRED")
	thread, err := svc.CreateThread(t.Context(), session, "Worker hosting")
	if err != nil {
		t.Fatal(err)
	}
	want(call("", http.MethodGet, "/api/push/pending", nil), http.StatusOK, `{"count":0,"newest":null}`)
	messages := "/api/threads/" + thread.ID + "/messages"
	want(call("", http.MethodPost, messages, map[string]string{"body": "by hand"}), http.StatusCreated, "by hand")
	want(call(key.Key, http.MethodPost, messages, map[string]string{"body": "by my agent"}), http.StatusCreated, "by my agent")
	want(call("", http.MethodGet, "/api/push/pending", nil), http.StatusOK, `{"count":1,"newest":{"thread_id":"`+thread.ID+`"`)
	want(call(key.Key, http.MethodGet, "/api/push/pending", nil), http.StatusForbidden, "BROWSER_SESSION_REQUIRED")
	if got := receiver.Take(); len(got) != 1 || got[0].Notification.Body != "homebox: by my agent" {
		t.Errorf("received %+v", got)
	}

	settings := "/api/push/settings"
	want(call("", http.MethodGet, settings, nil), http.StatusOK, `{"every_post":false}`)
	want(call("", http.MethodPatch, settings, map[string]any{}), http.StatusBadRequest, "every_post")
	want(call(key.Key, http.MethodPatch, settings, map[string]any{"every_post": true}), http.StatusForbidden, "BROWSER_SESSION_REQUIRED")
	want(call(key.Key, http.MethodGet, settings, nil), http.StatusForbidden, "BROWSER_SESSION_REQUIRED")
	want(call("", http.MethodPatch, settings, map[string]any{"every_post": true}), http.StatusOK, `{"every_post":true}`)
	want(call("", http.MethodGet, settings, nil), http.StatusOK, `{"every_post":true}`)
	want(call(key.Key, http.MethodPost, messages, map[string]string{"body": "right after"}), http.StatusCreated, "right after")
	if got := receiver.Take(); len(got) != 1 || got[0].Notification.Silent {
		t.Errorf("received %+v for a second post within the minute", got)
	}

	want(call("", http.MethodDelete, "/api/push/subscriptions", map[string]string{"endpoint": phone.Endpoint}), http.StatusOK, "true")
	want(call(key.Key, http.MethodPost, messages, map[string]string{"body": "too late"}), http.StatusCreated, "too late")
	if got := receiver.Take(); len(got) != 0 {
		t.Errorf("received %+v after turning notifications off", got)
	}
}
