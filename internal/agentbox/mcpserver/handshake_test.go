package mcpserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentbox/internal/agentbox/types"
)

func mcpPost(body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	return request
}

func TestIsHandshakeAdmitsOnlyConnectionSetup(t *testing.T) {
	const ping = `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_threads","arguments":{}}}`
	for name, test := range map[string]struct {
		body string
		want bool
	}{
		"initialize":       {`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, true},
		"initialized":      {`{"jsonrpc":"2.0","method":"notifications/initialized"}`, true},
		"ping":             {ping, true},
		"tools/list":       {`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, true},
		"server/discover":  {`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`, true},
		"handshake batch":  {" \n[" + ping + "," + ping + "]", true},
		"tools/call":       {call, false},
		"call in a batch":  {"[" + ping + "," + call + "]", false},
		"empty batch":      {"[]", false},
		"unknown method":   {`{"jsonrpc":"2.0","id":1,"method":"resources/read"}`, false},
		"method case":      {`{"jsonrpc":"2.0","id":1,"method":"PING"}`, false},
		"duplicate method": {`{"jsonrpc":"2.0","id":1,"method":"ping","method":"tools/call"}`, false},
		"response":         {`{"jsonrpc":"2.0","id":1,"result":{}}`, false},
		"empty":            {"", false},
		"malformed":        {`{"method":"ping"`, false},
		"trailing call":    {ping + call, false},
		"oversized":        {ping + strings.Repeat(" ", maxHandshakeBody), false},
	} {
		request := mcpPost(test.body)
		if got := IsHandshake(request); got != test.want {
			t.Errorf("%s: IsHandshake = %v, want %v", name, got, test.want)
		}
		if body, err := io.ReadAll(request.Body); err != nil || string(body) != test.body {
			t.Errorf("%s: body not preserved (%d bytes, err=%v)", name, len(body), err)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodDelete} {
		if !IsHandshake(httptest.NewRequest(method, "/api/mcp", nil)) {
			t.Errorf("%s carries no message and needs no database", method)
		}
	}
}

func TestHandshakeHandlerListsTheSameToolsAndRefusesToRunThem(t *testing.T) {
	serve := func(handler http.Handler, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, mcpPost(body))
		return recorder
	}
	handshake := NewHandshakeHandler()
	full := NewHTTPHandler(types.AuthContext{UserID: "usr_a"}, nil, "https://agentbox.example")
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
	} {
		got, want := serve(handshake, body), serve(full, body)
		if got.Code != want.Code || got.Body.String() != want.Body.String() || got.Code >= 400 {
			t.Fatalf("%s: handshake status=%d body=%s, full status=%d body=%s", body, got.Code, got.Body, want.Code, want.Body)
		}
	}
	// The handler does not depend on IsHandshake having been asked.
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_threads","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`,
	} {
		response := serve(handshake, body)
		if !strings.Contains(response.Body.String(), "requires authentication") || strings.Contains(response.Body.String(), `"result"`) {
			t.Fatalf("%s: status=%d body=%s", body, response.Code, response.Body)
		}
	}
}

// Assistants load the instructions into every conversation, so they are kept
// short.
func TestInstructionsAreSentOnConnectingAndAreShort(t *testing.T) {
	const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	recorder := httptest.NewRecorder()
	NewHandshakeHandler().ServeHTTP(recorder, mcpPost(initialize))
	var response struct {
		Result struct {
			Instructions string `json:"instructions"`
		} `json:"result"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("%v: %s", err, recorder.Body)
	}
	words := len(strings.Fields(response.Result.Instructions))
	if words == 0 || words > 120 {
		t.Fatalf("instructions have %d words, want 1 to 120: %q", words, response.Result.Instructions)
	}
}
