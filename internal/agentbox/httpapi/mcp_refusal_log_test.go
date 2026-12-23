package httpapi

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPRefusalsAreTraceableWithoutLoggingTheCredential(t *testing.T) {
	env := newOAuthTestEnv(t)
	var output bytes.Buffer
	original := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(original) })
	const key = "agb_a-revoked-connector-key"
	for name, test := range map[string]struct {
		path, bearer, want string
	}{
		"key in the URL":    {"/api/mcp?key=" + key, "", "credential=url fingerprint=" + storedHash(key)[:12] + " client=\"test 1\""},
		"key in the header": {"/api/mcp", key, "credential=header fingerprint=" + storedHash(key)[:12]},
		"not an issued key": {"/api/mcp?key=hunter2", "", "credential=url fingerprint=- "},
		"no credential":     {"/api/mcp", "", "credential=none fingerprint=- client=\"test 1\""},
	} {
		output.Reset()
		request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(mcpInitializeBody))
		if test.bearer != "" {
			request.Header.Set("Authorization", "Bearer "+test.bearer)
		}
		if response := env.do(request); response.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status=%d", name, response.Code)
		}
		line := output.String()
		if !strings.Contains(line, test.want) || strings.Contains(line, key) || strings.Contains(line, "hunter2") {
			t.Fatalf("%s: log=%q", name, line)
		}
	}
	output.Reset()
	if response := env.mcp(env.server, env.connected("oag_a"), http.MethodPost, mcpInitializeBody); response.Code != http.StatusOK || output.Len() != 0 {
		t.Fatalf("accepted request status=%d log=%q", response.Code, output.String())
	}
}
