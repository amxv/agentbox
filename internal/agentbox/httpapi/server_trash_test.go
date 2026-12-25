package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/types"
)

type brokenPurgeRepository struct{ *db.MemoryRepository }

func (r *brokenPurgeRepository) PurgeExpiredTrash(context.Context, int) (int, error) {
	return 0, errors.New(databaseFailureText)
}

func TestRenameDeleteAndRestoreOverHTTPAndMCP(t *testing.T) {
	memory := &db.MemoryRepository{}
	server := errorTestServer(t, memory, memory)
	created := sendJSON(server, http.MethodPost, "/api/threads", `{"title":"First","initial_message":"hello"}`)
	var payload struct{ Thread types.Thread }
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	path := "/api/threads/" + payload.Thread.ID
	userID := payload.Thread.OwnerUserID

	expect := func(response *httptest.ResponseRecorder, status int, code string) string {
		t.Helper()
		if response.Code != status {
			t.Fatalf("status=%d, want %d: %s", response.Code, status, response.Body.String())
		}
		if code != "" {
			if got, _ := restError(t, response); got != code {
				t.Fatalf("code=%s, want %s", got, code)
			}
		}
		return response.Body.String()
	}

	if body := expect(sendJSON(server, http.MethodPatch, path, `{"title":"Second"}`), http.StatusOK, ""); !strings.Contains(body, `"title":"Second"`) {
		t.Fatalf("renamed=%s", body)
	}
	for _, body := range []string{`{}`, `{"title":""}`, `{"title":"a\u0000b"}`, `{"title":"` + strings.Repeat("a", 201) + `"}`, `{"title":"Third","archived":true}`, `{"title":7}`, `not json`} {
		expect(sendJSON(server, http.MethodPatch, path, body), http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	if renamed := callTool(server, "rename_thread", `{"thread_id":"`+payload.Thread.ID+`","title":"Third"}`); !strings.Contains(renamed.Body.String(), `"title":"Third"`) {
		t.Fatalf("rename_thread=%s", renamed.Body.String())
	}
	if code, _ := toolError(t, callTool(server, "rename_thread", `{"thread_id":"`+payload.Thread.ID+`","title":""}`)); code != "INVALID_ARGUMENT" {
		t.Fatalf("code=%s", code)
	}

	list := func(query string) string {
		t.Helper()
		return expect(sendJSON(server, http.MethodGet, "/api/threads"+query, ""), http.StatusOK, "")
	}
	listed := func(query string) bool { return strings.Contains(list(query), payload.Thread.ID) }
	archive := func(arguments string, archived bool) {
		t.Helper()
		response := callTool(server, "archive_thread", `{"thread_id":"`+payload.Thread.ID+`"`+arguments+`}`)
		if want := map[bool]string{true: `"archived":true`, false: `"archived":false`}[archived]; !strings.Contains(response.Body.String(), want) {
			t.Fatalf("archive_thread %s = %s", arguments, response.Body.String())
		}
		if listed("") == archived || listed("?filter=archived") != archived {
			t.Fatalf("after archive_thread %s the thread is in the wrong list", arguments)
		}
	}
	archive("", true)
	archive(`,"archived":false`, false)
	archive(`,"archived":true`, true)
	expect(sendJSON(server, http.MethodPost, path+"/messages", `{"body":"news"}`), http.StatusCreated, "")
	if !listed("") {
		t.Fatal("a new post did not bring the archived thread back")
	}

	// Someone who can open the thread but doesn't own it.
	memory.Threads[0].OwnerUserID = "someone-else"
	memory.TeamMemberships = append(memory.TeamMemberships, types.TeamMembership{TeamID: "team", UserID: userID})
	memory.ThreadTeamShares = append(memory.ThreadTeamShares, types.ThreadTeamShare{ThreadID: payload.Thread.ID, TeamID: "team"})
	expect(sendJSON(server, http.MethodPatch, path, `{"title":"Mine"}`), http.StatusForbidden, "PERMISSION_DENIED")
	expect(sendJSON(server, http.MethodDelete, path, ""), http.StatusForbidden, "PERMISSION_DENIED")
	expect(sendJSON(server, http.MethodPost, path+"/restore", ""), http.StatusForbidden, "PERMISSION_DENIED")
	if code, _ := toolError(t, callTool(server, "rename_thread", `{"thread_id":"`+payload.Thread.ID+`","title":"Mine"}`)); code != "PERMISSION_DENIED" {
		t.Fatalf("code=%s", code)
	}
	memory.Threads[0].OwnerUserID = userID

	expect(sendJSON(server, http.MethodPut, path, ""), http.StatusMethodNotAllowed, "")
	expect(sendJSON(server, http.MethodGet, path+"/restore", ""), http.StatusMethodNotAllowed, "")
	if strings.Contains(list("")+expect(sendJSON(server, http.MethodGet, path, ""), http.StatusOK, ""), "deleted_at") {
		t.Fatal("a live thread shows deleted_at")
	}
	expect(sendJSON(server, http.MethodDelete, path, ""), http.StatusOK, "")
	for _, tail := range []string{"", "/view", "/messages", "/activity", "/visibility"} {
		expect(sendJSON(server, http.MethodGet, path+tail, ""), http.StatusNotFound, "THREAD_NOT_FOUND")
	}
	expect(sendJSON(server, http.MethodDelete, path, ""), http.StatusNotFound, "THREAD_NOT_FOUND")
	if listed("") || listed("?query=hello") || !strings.Contains(list("?filter=trash"), `"deleted_at":"`) {
		t.Fatal("the deleted thread is in the wrong list")
	}
	expect(sendJSON(server, http.MethodGet, "/api/threads?filter=trash&query=hello", ""), http.StatusBadRequest, "INVALID_ARGUMENT")
	expect(sendJSON(server, http.MethodPost, path+"/restore", ""), http.StatusOK, "")
	if !listed("") || listed("?filter=trash") {
		t.Fatal("the restored thread is in the wrong list")
	}
}

func TestFailedCleanupDoesNotFailTheRequestItRunsIn(t *testing.T) {
	memory := &db.MemoryRepository{}
	server := errorTestServer(t, &brokenPurgeRepository{memory}, memory)
	output := captureLog(t)
	if response := sendJSON(server, http.MethodPost, "/api/threads", `{"title":"First"}`); response.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", response.Code, response.Body.String())
	}
	if response := sendJSON(server, http.MethodDelete, "/api/threads/"+memory.Threads[0].ID, ""); response.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", response.Code, response.Body.String())
	}
	if strings.Count(output.String(), databaseFailureText) != 2 {
		t.Fatalf("log=%s", output.String())
	}
}
