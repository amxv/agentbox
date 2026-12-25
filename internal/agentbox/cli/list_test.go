package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListFilters(t *testing.T) {
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")
	requested := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.URL.RequestURI()
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"threads":[{"id":"thr_1","title":"Old plan","updated_at":"2026-12-24T09:00:00.000Z","created_by":"agent","deleted_at":"2026-12-25T09:00:00.000Z"}]}`))
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")
	for _, test := range []struct {
		args    []string
		request string
		output  string
	}{
		{[]string{"list"}, "/api/threads?limit=50", "thr_1\t"},
		{[]string{"list", "--filter", "archived", "-n", "5"}, "/api/threads?filter=archived&limit=5", "thr_1\t"},
		{[]string{"list", "--filter", "trash"}, "/api/threads?filter=trash&limit=50", "Deleted 2026-12-25T09:00:00.000Z · Restore with: agentbox restore thr_1\n"},
		{[]string{"list", "--filter", "trash", "--json"}, "/api/threads?filter=trash&limit=50", `"deleted_at": "2026-12-25T09:00:00.000Z"`},
		{[]string{"list", "--created-by", "my agent", "--updated-after", "2026-12-25T09:00:00+02:00"}, "/api/threads?created_by=my+agent&limit=50&updated_after=2026-12-25T09%3A00%3A00%2B02%3A00", "thr_1\t"},
		{[]string{"list", "trash"}, "", "Usage: agentbox list"},
	} {
		requested = ""
		var out, stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, HTTPClient: server.Client()}
		code := runner.Run(test.args)
		if requested != test.request || !strings.Contains(out.String()+stderr.String(), test.output) || (code == 0) != (test.request != "") {
			t.Errorf("%v: code=%d request=%q output=%q", test.args, code, requested, out.String()+stderr.String())
		}
	}
}
