package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestThreadActions(t *testing.T) {
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")
	requested := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requested = strings.TrimSpace(r.Method + " " + r.URL.Path + " " + string(body))
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"thread":{"id":"thr_1","title":"New title"},"reader":{"archived":true}}`))
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")
	for _, test := range []struct {
		args    []string
		request string
		output  string
	}{
		{[]string{"rename", "thr_1", "New title"}, `PATCH /api/threads/thr_1 {"title":"New title"}`, "thr_1\tNew title\n"},
		{[]string{"archive", "thr_1"}, `PATCH /api/threads/thr_1/reader-state {"archived":true}`, "agentbox archive thr_1 --undo"},
		{[]string{"archive", "thr_1", "--undo"}, `PATCH /api/threads/thr_1/reader-state {"archived":false}`, "back in your list"},
		{[]string{"delete", "thr_1"}, `DELETE /api/threads/thr_1`, "You can restore it for 30 days with: agentbox restore thr_1\n"},
		{[]string{"delete", "thr_1", "--json"}, `DELETE /api/threads/thr_1`, `"ok": true`},
		{[]string{"restore", "thr_1"}, `POST /api/threads/thr_1/restore`, "Restored thr_1\tNew title\n"},
		{[]string{"rename", "thr_1", "Two", "words"}, "", "Usage: agentbox rename"},
		{[]string{"delete", " "}, "", "Usage: agentbox delete"},
		{[]string{"delete", "thr_1", "thr_2"}, "", "Usage: agentbox delete"},
		{[]string{"restore"}, "", "Usage: agentbox restore"},
		{[]string{"delete", "--help"}, "", "You can restore it for 30 days"},
	} {
		requested = ""
		var out, stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: failingReader{t}, HTTPClient: server.Client()}
		code := runner.Run(test.args)
		if requested != test.request || !strings.Contains(out.String()+stderr.String(), test.output) {
			t.Errorf("%v: code=%d request=%q output=%q", test.args, code, requested, out.String()+stderr.String())
		}
		if wantFailure := strings.HasPrefix(test.output, "Usage:"); (code != 0) != wantFailure {
			t.Errorf("%v: code=%d", test.args, code)
		}
	}
}

// failingReader fails a command that waits for an answer, because agents run the
// CLI without a terminal.
type failingReader struct{ t *testing.T }

func (r failingReader) Read([]byte) (int, error) {
	r.t.Error("the command read its input")
	return 0, io.EOF
}
