package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
)

// sendWithKey posts JSON with an Idempotency-Key header.
func sendWithKey(server *Server, path string, body string, key string) *httptest.ResponseRecorder {
	return sendBodyWithKey(server, path, "application/json", strings.NewReader(body), key)
}

func sendBodyWithKey(server *Server, path string, contentType string, body io.Reader, key string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, body)
	request.Header.Set("Authorization", "Bearer dev-key")
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Idempotency-Key", key)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

func TestIdempotencyKeysOverHTTPAndMCP(t *testing.T) {
	repo := &db.MemoryRepository{}
	server := errorTestServer(t, repo, repo)
	type written struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		Message struct {
			ID     string `json:"id"`
			Assets []any  `json:"assets"`
		} `json:"message"`
	}
	rest := func(response *httptest.ResponseRecorder) written {
		t.Helper()
		var result written
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusCreated {
			t.Fatalf("status=%d body=%s err=%v", response.Code, response.Body.String(), err)
		}
		return result
	}
	tool := func(name string, arguments string) written {
		t.Helper()
		response := callTool(server, name, arguments)
		var result struct {
			Result struct {
				IsError           bool    `json:"isError"`
				StructuredContent written `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Result.IsError {
			t.Fatalf("%s: body=%s err=%v", name, response.Body.String(), err)
		}
		return result.Result.StructuredContent
	}
	form := func(messages string, file string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("body", "With a file")
		part, _ := writer.CreateFormFile("asset", "a.txt")
		_, _ = part.Write([]byte(file))
		_ = writer.Close()
		return sendBodyWithKey(server, messages, writer.FormDataContentType(), &body, "form")
	}

	thread := rest(sendWithKey(server, "/api/threads", `{"title":"Findings"}`, "thread"))
	started := rest(sendWithKey(server, "/api/threads", `{"title":"Findings","initial_message":"First"}`, "started"))
	messages := "/api/threads/" + thread.Thread.ID + "/messages"
	message := rest(sendWithKey(server, messages, `{"body":"Result"}`, "post"))
	file := rest(form(messages, "one"))
	if thread.Thread.ID == "" || started.Message.ID == "" || message.Message.ID == "" || len(file.Message.Assets) != 1 {
		t.Fatalf("thread=%v started=%v message=%v file=%v", thread, started, message, file)
	}
	arguments := `{"thread_id":"` + thread.Thread.ID + `","body":"Result","idempotency_key":"post"}`
	for name, again := range map[string][2]string{
		"thread":                {rest(sendWithKey(server, "/api/threads", `{"title":"Findings"}`, "thread")).Thread.ID, thread.Thread.ID},
		"thread with a message": {rest(sendWithKey(server, "/api/threads", `{"title":"Findings","initial_message":"First"}`, "started")).Message.ID, started.Message.ID},
		"message":               {rest(sendWithKey(server, messages, `{"body":"Result"}`, "post")).Message.ID, message.Message.ID},
		"form":                  {rest(form(messages, "one")).Message.ID, file.Message.ID},
		// REST and MCP describe the same request in the same way.
		"tool: thread":  {tool("create_thread", `{"title":"Findings","idempotency_key":"thread"}`).Thread.ID, thread.Thread.ID},
		"tool: started": {tool("create_thread", `{"title":"Findings","initial_message":"First","idempotency_key":"started"}`).Message.ID, started.Message.ID},
		"tool: message": {tool("post_message", arguments).Message.ID, message.Message.ID},
	} {
		if again[0] != again[1] {
			t.Errorf("%s: a repeat returned %s, want %s", name, again[0], again[1])
		}
	}
	if len(repo.Threads) != 2 || len(repo.Messages) != 3 {
		t.Fatalf("stored %d threads and %d messages", len(repo.Threads), len(repo.Messages))
	}

	for name, response := range map[string]*httptest.ResponseRecorder{
		"thread":  sendWithKey(server, "/api/threads", `{"title":"Other"}`, "thread"),
		"message": sendWithKey(server, messages, `{"body":"Other"}`, "post"),
		"form":    form(messages, "two"),
	} {
		if code, _ := restError(t, response); response.Code != http.StatusConflict || code != "IDEMPOTENCY_KEY_REUSED" {
			t.Errorf("%s with other content: %d %s", name, response.Code, response.Body.String())
		}
	}
	if code, _ := toolError(t, callTool(server, "post_message", strings.Replace(arguments, "Result", "Other", 1))); code != "IDEMPOTENCY_KEY_REUSED" {
		t.Errorf("tool with other content: %s", code)
	}
}
