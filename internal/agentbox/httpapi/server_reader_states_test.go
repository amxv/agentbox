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
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"
)

func TestReaderStateOverHTTPAndMCP(t *testing.T) {
	repo := &db.MemoryRepository{}
	passwordHash, err := authpkg.HashPassword("browser-password")
	if err != nil {
		t.Fatal(err)
	}
	owner := testUser("", "reader_owner", "owner@example.com", "Owner", "", passwordHash)
	owner.IsOwner = true
	repo.Users = append(repo.Users, owner, testUser("", "reader_mate", "mate@example.com", "Mate", "", passwordHash))
	repo.Teams = append(repo.Teams, types.Team{ID: "team_readers", Slug: "readers", Name: "Readers"})
	repo.TeamMemberships = append(repo.TeamMemberships,
		types.TeamMembership{TeamID: "team_readers", UserID: "reader_owner"},
		types.TeamMembership{TeamID: "team_readers", UserID: "reader_mate"})
	svc := service.New(repo, &assets.FakeStore{})
	server := NewServer(config.Config{SessionCookieName: config.DefaultSessionCookieName}, svc)

	request := func(credential any, method string, path string, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		switch credential := credential.(type) {
		case *http.Cookie:
			r.AddCookie(credential)
		case string:
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, r)
		return response
	}
	login := func(email string) *http.Cookie {
		t.Helper()
		response := request(nil, http.MethodPost, "/api/auth/login", `{"email":"`+email+`","password":"browser-password"}`)
		if response.Code != http.StatusOK {
			t.Fatalf("login: %d %s", response.Code, response.Body.String())
		}
		return response.Result().Cookies()[0]
	}
	browser, mate := login("owner@example.com"), login("mate@example.com")
	session := types.AuthContext{UserID: owner.ID, UserDisplayName: owner.DisplayName, SubjectType: types.AuthSubjectUserSession, SessionID: "session", ActorName: "Web dashboard"}
	agent, err := svc.CreateAPIKey(t.Context(), session, "agent")
	if err != nil {
		t.Fatal(err)
	}
	raycast, err := svc.CreateAPIKeyWithPurposeAndScopes(t.Context(), session, "laptop", "raycast", service.ConnectorAPIKeyScopes("raycast"))
	if err != nil {
		t.Fatal(err)
	}
	thread, err := svc.CreateThread(t.Context(), session, "Reader state")
	if err != nil {
		t.Fatal(err)
	}
	public := true
	shared, err := svc.ManageThreadVisibility(t.Context(), session, thread.ID, "https://agentbox.example", types.ManageThreadVisibilityInput{AddTeams: []string{"readers"}, Public: &public})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/threads/" + thread.ID
	post := func(credential any) {
		t.Helper()
		if response := request(credential, http.MethodPost, path+"/messages", `{"body":"hello"}`); response.Code != http.StatusCreated {
			t.Fatalf("post: %d %s", response.Code, response.Body.String())
		}
	}
	reader := func(credential any, listPath string) string {
		t.Helper()
		response := request(credential, http.MethodGet, listPath, "")
		var payload struct {
			Thread  *struct{ Reader json.RawMessage }
			Threads []struct{ Reader json.RawMessage }
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || response.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", listPath, response.Code, response.Body.String())
		}
		if payload.Thread != nil {
			return string(payload.Thread.Reader)
		}
		if len(payload.Threads) != 1 {
			return "not listed"
		}
		return string(payload.Threads[0].Reader)
	}

	post(browser)
	post(raycast.Key)
	post(agent.Key)
	const oneUnread = `{"unread_count":1,"last_read_position":0,"archived":false,"muted":false}`
	for _, listPath := range []string{"/api/threads", "/api/threads?query=reader", path + "/view"} {
		if got := reader(browser, listPath); got != oneUnread {
			t.Fatalf("%s reader=%s", listPath, got)
		}
		if got := reader(mate, listPath); !strings.Contains(got, `"unread_count":3`) {
			t.Fatalf("%s mate reader=%s", listPath, got)
		}
	}

	// Reading as an agent, or asking to be marked as read by one, changes nothing.
	refused := request(agent.Key, http.MethodPatch, path+"/reader-state", `{"read_through":3,"archived":true}`)
	if code, message := restError(t, refused); refused.Code != http.StatusForbidden || code != "BROWSER_SESSION_REQUIRED" || !strings.Contains(message, "dashboard") {
		t.Fatalf("agent read_through: %d %s", refused.Code, refused.Body.String())
	}
	if refused := request(agent.Key, http.MethodPost, "/api/me/read-all", ""); refused.Code != http.StatusForbidden {
		t.Fatalf("agent read-all: %d %s", refused.Code, refused.Body.String())
	}
	if got := reader(agent.Key, path+"/view"); got != oneUnread {
		t.Fatalf("reader after an agent read the thread=%s", got)
	}

	for _, body := range []string{`{}`, `{"read_through":-1}`, `{"read_through":1.5}`, `{"read_through":3,"surprise":true}`, `{"archived":"yes"}`} {
		if response := request(browser, http.MethodPatch, path+"/reader-state", body); response.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", body, response.Code, response.Body.String())
		}
	}
	if response := request(browser, http.MethodPatch, "/api/threads/thr_missing/reader-state", `{"archived":true}`); response.Code != http.StatusNotFound {
		t.Fatalf("missing thread: %d", response.Code)
	}
	if response := request(nil, http.MethodPatch, path+"/reader-state", `{"archived":true}`); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", response.Code)
	}

	read := request(browser, http.MethodPatch, path+"/reader-state", `{"read_through":3}`)
	if got := strings.TrimSpace(read.Body.String()); got != `{"reader":{"unread_count":0,"last_read_position":3,"archived":false,"muted":false}}` {
		t.Fatalf("read_through: %d %s", read.Code, got)
	}
	if got := reader(mate, "/api/threads"); !strings.Contains(got, `"unread_count":3`) {
		t.Fatalf("reading changed a teammate's state: %s", got)
	}

	// An agent can archive for the person it acts for, and MCP lists agree.
	mcpList := func() string {
		return callToolAs(server, agent.Key, "list_threads", `{}`).Body.String()
	}
	if response := request(agent.Key, http.MethodPatch, path+"/reader-state", `{"archived":true}`); response.Code != http.StatusOK {
		t.Fatalf("agent archive: %d %s", response.Code, response.Body.String())
	}
	if got := reader(browser, "/api/threads"); got != "not listed" {
		t.Fatalf("archived thread is still listed: %s", got)
	}
	if got := reader(browser, "/api/threads?filter=archived"); !strings.Contains(got, `"archived":true`) {
		t.Fatalf("archived filter: %s", got)
	}
	if got := reader(mate, "/api/threads"); !strings.Contains(got, `"archived":false`) {
		t.Fatalf("archiving reached a teammate: %s", got)
	}
	if got := mcpList(); strings.Contains(got, thread.ID) {
		t.Fatalf("MCP lists an archived thread: %s", got)
	}
	post(mate)
	if got := reader(browser, "/api/threads"); got != `{"unread_count":1,"last_read_position":3,"archived":false,"muted":false}` {
		t.Fatalf("after a new post: %s", got)
	}
	if got := mcpList(); !strings.Contains(got, thread.ID) {
		t.Fatalf("MCP does not list the thread again: %s", got)
	}
	if response := request(browser, http.MethodPost, "/api/me/read-all", ""); response.Code != http.StatusOK {
		t.Fatalf("read-all: %d %s", response.Code, response.Body.String())
	}
	if got := reader(browser, "/api/threads"); !strings.Contains(got, `"unread_count":0,"last_read_position":4`) {
		t.Fatalf("after read-all: %s", got)
	}

	// These responses are not read on behalf of one person.
	token := strings.TrimPrefix(shared.PublicURL, "https://agentbox.example/share/")
	for _, publicPath := range []string{"/api/public/threads/" + token, "/api/public/threads/" + token + "/markdown", "/api/owner/content/threads", "/api/owner/content" + strings.TrimPrefix(path, "/api")} {
		response := request(browser, http.MethodGet, publicPath, "")
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), `"reader"`) || strings.Contains(response.Body.String(), "unread") {
			t.Fatalf("GET %s: %d %s", publicPath, response.Code, response.Body.String())
		}
	}
}

func callToolAs(server *Server, key string, name string, arguments string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, r)
	return response
}
