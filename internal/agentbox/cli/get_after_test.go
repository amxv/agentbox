package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetAfterReadsOnlyNewMessages(t *testing.T) {
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")
	requested := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.RequestURI())
		w.Header().Set("content-type", "application/json")
		if r.URL.Query().Get("after") == "14" {
			_, _ = w.Write([]byte(`{"messages":[],"has_more":false,"next_after":14}`))
			return
		}
		_ = json.NewEncoder(w).Encode(messagePage{
			Messages: []message{{ID: "msg_13", ThreadID: "thr_1", Author: "agent", Body: "thirteen", Position: 13, Assets: []asset{{ID: "asset_1", FileName: "log.txt", SizeBytes: 3}}}},
			HasMore:  true, NextAfter: 13,
		})
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")
	run := func(wantCode int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
		if code := runner.Run(append([]string{"get"}, args...)); code != wantCode {
			t.Fatalf("get %v: code=%d stderr=%s", args, code, stderr.String())
		}
		return out.String() + stderr.String()
	}
	contains := func(output string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	}

	page := run(0, "thr_1", "--after", "12", "--limit", "1")
	contains(page, "Thread: thr_1\nMessages after 12: 1\n", "## Message msg_13\nPosition: 13\n", "thirteen", "- log.txt", "More messages: agentbox get thr_1 --after 13 --limit 1")
	// The numbers that download takes count from the start of the thread.
	if strings.Contains(page, "[1]") {
		t.Fatalf("a partial read numbered its attachments:\n%s", page)
	}
	empty := run(0, "thr_1", "--after=14")
	contains(empty, "Messages after 14: 0\n")
	if strings.Contains(empty, "More messages") {
		t.Fatalf("empty page offers more:\n%s", empty)
	}

	var data messagePage
	if err := json.Unmarshal([]byte(run(0, "thr_1", "--after", "12", "--json")), &data); err != nil || len(data.Messages) != 1 || data.Messages[0].Position != 13 || !data.HasMore || data.NextAfter != 13 {
		t.Fatalf("json page=%+v err=%v", data, err)
	}
	path := filepath.Join(t.TempDir(), "new.md")
	contains(run(0, "thr_1", "--after", "12", "-o", path), "Saved 1 message (", "More messages: agentbox get thr_1 --after 13")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	contains(string(saved), "# Messages after 12\n", "- Position: 13\n", "thirteen", "`log.txt`")

	if got := strings.Join(requested, " "); got != "/api/threads/thr_1/messages?after=12&limit=1 /api/threads/thr_1/messages?after=14 /api/threads/thr_1/messages?after=12 /api/threads/thr_1/messages?after=12" {
		t.Fatalf("requests = %s", got)
	}
	contains(run(1, "msg_1", "--after", "12"), "--after and --limit need a thread ID")
}
