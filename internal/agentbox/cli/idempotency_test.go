package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWritesSendTheIdempotencyKey(t *testing.T) {
	t.Setenv("AGENTBOX_PROFILE", "")
	t.Setenv("AGENTBOX_PROFILES", "")
	t.Setenv("AGENTBOX_URL", "")
	keys := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"thread":{"id":"thr_1"},"message":{"id":"msg_1"}}`))
	}))
	defer server.Close()
	t.Setenv("AGENTBOX_BASE_URL", server.URL)
	t.Setenv("AGENTBOX_API_KEY", "dev-key")
	file := filepath.Join(t.TempDir(), "log.txt")
	if err := os.WriteFile(file, []byte("log"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"create", "Title", "--idempotency-key", "one"},
		{"post", "thr_1", "Body", "--idempotency-key=two"},
		{"post", "thr_1", "Body", "--asset", file, "--idempotency-key", "three"},
		{"post", "thr_1", "Body"},
	} {
		var out, stderr bytes.Buffer
		runner := &Runner{Stdout: &out, Stderr: &stderr, Stdin: bytes.NewReader(nil), HTTPClient: server.Client()}
		if code := runner.Run(args); code != 0 {
			t.Fatalf("%v: code=%d stderr=%s", args, code, stderr.String())
		}
	}
	if !slices.Equal(keys, []string{"one", "two", "three", ""}) {
		t.Fatalf("keys=%q", keys)
	}
}
