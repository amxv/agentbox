package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
)

func TestThreadFiltersWorkWithAndWithoutQuery(t *testing.T) {
	memory := &db.MemoryRepository{}
	server := errorTestServer(t, memory, memory)
	for _, title := range []string{"Old plan", "New plan"} {
		if created := sendJSON(server, http.MethodPost, "/api/threads", `{"title":"`+title+`"}`); created.Code != http.StatusCreated {
			t.Fatalf("%d %s", created.Code, created.Body.String())
		}
	}
	memory.Threads[0].UpdatedAt, memory.Threads[0].CreatedBy = "2026-12-25T09:00:00.000Z", "first agent"
	memory.Threads[1].UpdatedAt, memory.Threads[1].CreatedBy = "2026-12-25T10:00:00.000Z", "second agent"

	for _, test := range []struct {
		filters url.Values
		tool    string
		want    string
	}{
		{url.Values{}, `{}`, "Old plan, New plan"},
		{url.Values{"created_by": {"first agent"}}, `{"created_by":"first agent"}`, "Old plan"},
		{url.Values{"updated_after": {"2026-12-25T09:30:00Z"}}, `{"updated_after":"2026-12-25T09:30:00Z"}`, "New plan"},
		{url.Values{"created_by": {"first agent"}, "updated_after": {"2026-12-25T09:30:00Z"}}, `{"created_by":"first agent","updated_after":"2026-12-25T09:30:00Z"}`, ""},
	} {
		found := func(response *httptest.ResponseRecorder) string {
			t.Helper()
			if response.Code != http.StatusOK {
				t.Fatalf("%d %s", response.Code, response.Body.String())
			}
			var titles []string
			for _, title := range []string{"Old plan", "New plan"} {
				if strings.Contains(response.Body.String(), title) {
					titles = append(titles, title)
				}
			}
			return strings.Join(titles, ", ")
		}
		if got := found(sendJSON(server, http.MethodGet, "/api/threads?"+test.filters.Encode(), "")); got != test.want {
			t.Errorf("list %v=%q, want %q", test.filters, got, test.want)
		}
		if got := found(callTool(server, "list_threads", test.tool)); got != test.want {
			t.Errorf("list_threads %s=%q, want %q", test.tool, got, test.want)
		}
		test.filters.Set("query", "plan")
		if got := found(sendJSON(server, http.MethodGet, "/api/threads?"+test.filters.Encode(), "")); got != test.want {
			t.Errorf("search %v=%q, want %q", test.filters, got, test.want)
		}
	}

	for _, query := range []string{"updated_after=yesterday", "updated_after=yesterday&query=plan"} {
		response := sendJSON(server, http.MethodGet, "/api/threads?"+query, "")
		if code, message := restError(t, response); response.Code != http.StatusBadRequest || code != "INVALID_ARGUMENT" || !strings.Contains(message, "updated_after") {
			t.Errorf("%s: %d %s", query, response.Code, response.Body.String())
		}
	}
	if code, _ := toolError(t, callTool(server, "list_threads", `{"updated_after":"yesterday"}`)); code != "INVALID_ARGUMENT" {
		t.Errorf("list_threads code=%s", code)
	}
}
