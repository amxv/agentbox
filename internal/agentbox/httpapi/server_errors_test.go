package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentbox/internal/agentbox/assets"
	"agentbox/internal/agentbox/config"
	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/service"
	"agentbox/internal/agentbox/types"

	"github.com/jackc/pgx/v5/pgconn"
)

const databaseFailureText = `ERROR: relation "secret_table" does not exist (SQLSTATE 42P01)`

// brokenRepository fails the way a database does, after authentication or
// during it.
type brokenRepository struct {
	*db.MemoryRepository
	failure    error
	brokenAuth bool
}

func (r *brokenRepository) ListThreadsPage(context.Context, string, types.ThreadListParams) (types.ThreadPage, error) {
	return types.ThreadPage{}, r.failure
}

func (r *brokenRepository) CreateThread(context.Context, string, string, types.AuthContext, ...types.IdempotencyKey) (types.Thread, error) {
	return types.Thread{}, r.failure
}

func (r *brokenRepository) AcquirePublicThreadLease(context.Context, string) (types.PublicThreadAuthorizationLease, error) {
	return nil, r.failure
}

func (r *brokenRepository) FindUserByEmail(context.Context, string) (*types.User, error) {
	return nil, r.failure
}

func (r *brokenRepository) FindAPIKeyBySecret(ctx context.Context, key string) (*types.APIKey, *types.User, error) {
	if r.brokenAuth {
		return nil, nil, r.failure
	}
	return r.MemoryRepository.FindAPIKeyBySecret(ctx, key)
}

// errorTestServer serves repo with one API key, "dev-key", and file limits
// small enough to exceed in a test.
func errorTestServer(t *testing.T, repo service.Repository, memory *db.MemoryRepository) *Server {
	t.Helper()
	svc := service.New(repo, &assets.FakeStore{MaxFileSizeBytes: 1024})
	if _, err := svc.CreateAPIKey(t.Context(), authContext("global", "local"), "local"); err != nil {
		t.Fatal(err)
	}
	memory.APIKeys[0].Key = "dev-key"
	memory.APIKeys[0].TokenHash = dbHashForTest("dev-key")
	memory.APIKeys[0].Scopes = append(memory.APIKeys[0].Scopes, "keys:read", "keys:write")
	return NewServer(config.Config{MultipartLimitBytes: 1024}, svc)
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	original := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(original) })
	return &output
}

func send(server *Server, method string, path string, contentType string, body io.Reader) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, body)
	request.Header.Set("Authorization", "Bearer dev-key")
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json, text/event-stream")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

func sendJSON(server *Server, method string, path string, body string) *httptest.ResponseRecorder {
	return send(server, method, path, "application/json", strings.NewReader(body))
}

func callTool(server *Server, name string, arguments string) *httptest.ResponseRecorder {
	return sendJSON(server, http.MethodPost, "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`)
}

func restError(t *testing.T, response *httptest.ResponseRecorder) (code string, message string) {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("error body is not JSON: %v body=%s", err, response.Body.String())
	}
	return payload.Code, payload.Error
}

func toolError(t *testing.T, response *httptest.ResponseRecorder) (code string, message string) {
	t.Helper()
	var payload struct {
		Result struct {
			IsError           bool `json:"isError"`
			StructuredContent struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("tool result is not JSON: %v body=%s", err, response.Body.String())
	}
	if !payload.Result.IsError {
		t.Fatalf("tool call succeeded: %s", response.Body.String())
	}
	return payload.Result.StructuredContent.Error.Code, payload.Result.StructuredContent.Error.Message
}

func TestUnexpectedFailuresAreLoggedAndNotShownToTheCaller(t *testing.T) {
	memory := &db.MemoryRepository{}
	repo := &brokenRepository{MemoryRepository: memory, failure: errors.New(databaseFailureText)}
	server := errorTestServer(t, repo, memory)
	output := captureLog(t)

	for name, test := range map[string]struct {
		brokenAuth bool
		send       func() *httptest.ResponseRecorder
		mcp        bool
		wantLog    string
	}{
		"REST read": {
			send:    func() *httptest.ResponseRecorder { return sendJSON(server, http.MethodGet, "/api/threads", "") },
			wantLog: `GET "/api/threads"`,
		},
		"REST write": {
			send: func() *httptest.ResponseRecorder {
				return sendJSON(server, http.MethodPost, "/api/threads", `{"title":"private title"}`)
			},
			wantLog: `POST "/api/threads"`,
		},
		"REST authentication": {
			brokenAuth: true,
			send:       func() *httptest.ResponseRecorder { return sendJSON(server, http.MethodGet, "/api/me", "") },
			wantLog:    `GET "/api/me"`,
		},
		"login": {
			send: func() *httptest.ResponseRecorder {
				return sendJSON(server, http.MethodPost, "/api/auth/login", `{"email":"private title","password":"private title"}`)
			},
			wantLog: `POST "/api/auth/login"`,
		},
		"public link": {
			send: func() *httptest.ResponseRecorder {
				return sendJSON(server, http.MethodGet, "/api/public/threads/agpub_private-title/markdown", "")
			},
			wantLog: `GET "/api/public/threads/{token}/markdown"`,
		},
		"MCP authentication": {
			brokenAuth: true,
			send:       func() *httptest.ResponseRecorder { return callTool(server, "list_threads", `{}`) },
			wantLog:    `POST "/api/mcp"`,
		},
		"MCP read": {
			send:    func() *httptest.ResponseRecorder { return callTool(server, "list_threads", `{}`) },
			mcp:     true,
			wantLog: "tool=list_threads",
		},
		"MCP write": {
			send: func() *httptest.ResponseRecorder {
				return callTool(server, "create_thread", `{"title":"private title"}`)
			},
			mcp:     true,
			wantLog: "tool=create_thread",
		},
	} {
		t.Run(name, func(t *testing.T) {
			output.Reset()
			repo.brokenAuth = test.brokenAuth
			response := test.send()
			code, message := "", ""
			if test.mcp {
				code, message = toolError(t, response)
			} else {
				if response.Code != http.StatusInternalServerError {
					t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
				}
				code, message = restError(t, response)
			}
			if code != "INTERNAL_ERROR" || message == "" || strings.Contains(response.Body.String(), "secret_table") || strings.Contains(response.Body.String(), "SQLSTATE") {
				t.Fatalf("code=%q body=%s", code, response.Body.String())
			}
			line := output.String()
			if !strings.Contains(line, "secret_table") || !strings.Contains(line, test.wantLog) {
				t.Fatalf("log = %q, want the cause and %q", line, test.wantLog)
			}
			if strings.Contains(line, "private") || strings.Contains(line, "dev-key") {
				t.Fatalf("log holds request data: %q", line)
			}
		})
	}
}

func TestTextTheDatabaseRefusesIsBadInput(t *testing.T) {
	memory := &db.MemoryRepository{}
	repo := &brokenRepository{MemoryRepository: memory}
	server := errorTestServer(t, repo, memory)
	for state, want := range map[string]string{"22021": "can't be stored", "22P05": "can't be stored", "54000": "too long"} {
		repo.failure = &pgconn.PgError{Severity: "ERROR", Code: state, Message: "secret_table"}
		response := sendJSON(server, http.MethodGet, "/api/threads", "")
		code, message := restError(t, response)
		if response.Code != http.StatusBadRequest || code != "INVALID_ARGUMENT" || !strings.Contains(message, want) || strings.Contains(message, "secret_table") {
			t.Fatalf("%s: status=%d body=%s", state, response.Code, response.Body.String())
		}
	}
}

func TestBadInputNamesTheProblem(t *testing.T) {
	repo := &db.MemoryRepository{}
	server := errorTestServer(t, repo, repo)
	output := captureLog(t)
	created := sendJSON(server, http.MethodPost, "/api/threads", `{"title":"Errors"}`)
	var thread struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &thread); err != nil || thread.Thread.ID == "" {
		t.Fatalf("create: %v body=%s", err, created.Body.String())
	}
	messages := "/api/threads/" + thread.Thread.ID + "/messages"
	upload := func(body string, size int) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			var form bytes.Buffer
			writer := multipart.NewWriter(&form)
			_ = writer.WriteField("body", body)
			part, _ := writer.CreateFormFile("asset", "a.txt")
			_, _ = part.Write(bytes.Repeat([]byte("x"), size))
			_ = writer.Close()
			return send(server, http.MethodPost, messages, writer.FormDataContentType(), &form)
		}
	}
	rest := func(method string, path string, body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return sendJSON(server, method, path, body) }
	}
	tool := func(name string, arguments string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			return callTool(server, name, strings.ReplaceAll(arguments, "THREAD", thread.Thread.ID))
		}
	}
	tooBig := `{"body":"` + strings.Repeat("x", 1_200_000) + `"}`

	for _, test := range []struct {
		name    string
		send    func() *httptest.ResponseRecorder
		status  int // 0 for an MCP tool error
		code    string
		message string
	}{
		{"empty title", rest("POST", "/api/threads", `{"title":""}`), 400, "INVALID_ARGUMENT", "title is required."},
		{"long title", rest("POST", "/api/threads", `{"title":"`+strings.Repeat("x", 201)+`"}`), 400, "INVALID_ARGUMENT", "The title is too long. Use at most 200 characters."},
		{"NUL in title", rest("POST", "/api/threads", `{"title":"a\u0000b"}`), 400, "INVALID_ARGUMENT", "title contains a NUL character"},
		{"NUL in first message", rest("POST", "/api/threads", `{"title":"a","initial_message":"a\u0000b"}`), 400, "INVALID_ARGUMENT", "body contains a NUL character"},
		{"NUL in body", rest("POST", messages, `{"body":"a\u0000b"}`), 400, "INVALID_ARGUMENT", "body contains a NUL character"},
		{"NUL in form body", upload("a\x00b", 1), 400, "INVALID_ARGUMENT", "body contains a NUL character"},
		{"broken UTF-8 in form body", upload("a\xffb", 1), 400, "INVALID_ARGUMENT", "body must be valid UTF-8"},
		{"content type of message", rest("POST", messages, `{"body":"x","body_content_type":"text/html"}`), 400, "INVALID_ARGUMENT", "body_content_type must be"},
		{"content type of first message", rest("POST", "/api/threads", `{"title":"a","initial_message":"x","body_content_type":"text/html"}`), 400, "INVALID_ARGUMENT", "body_content_type must be"},
		{"long idempotency key", func() *httptest.ResponseRecorder {
			return sendWithKey(server, messages, `{"body":"x"}`, strings.Repeat("k", 201))
		}, 400, "INVALID_ARGUMENT", "idempotency key must be at most 200 characters."},
		{"broken JSON", rest("POST", "/api/threads", `{"title":`), 400, "INVALID_ARGUMENT", "Expected a JSON request body."},
		{"unknown field", rest("POST", messages, `{"text":"x"}`), 400, "INVALID_ARGUMENT", "only supported fields"},
		{"JSON over the limit", rest("POST", "/api/threads", tooBig), 413, "PAYLOAD_TOO_LARGE", "1 MB (1048576 bytes)"},
		{"strict JSON over the limit", rest("POST", messages, tooBig), 413, "PAYLOAD_TOO_LARGE", "1 MB (1048576 bytes)"},
		{"padding over the limit", rest("POST", messages, `{"body":"x"}`+strings.Repeat(" ", 1_200_000)), 413, "PAYLOAD_TOO_LARGE", "1 MB (1048576 bytes)"},
		{"file over the limit", upload("x", 1025), 413, "PAYLOAD_TOO_LARGE", "File is too large. The limit is 1 KB."},
		{"form over the limit", upload("x", 1_200_000), 413, "PAYLOAD_TOO_LARGE", "File is too large. The limit is 1 KB."},
		{"broken form", func() *httptest.ResponseRecorder {
			return send(server, "POST", messages, "multipart/form-data; boundary=x", strings.NewReader("nonsense"))
		}, 400, "INVALID_ARGUMENT", "multipart/form-data"},
		{"upload over the limit", rest("POST", "/api/threads/"+thread.Thread.ID+"/uploads", `{"files":[{"file_name":"a","size_bytes":1025,"sha256":"`+strings.Repeat("a", 64)+`"}]}`), 400, "INVALID_ARGUMENT", "File is too large. The limit is 1 KB."},
		{"upload checksum", rest("POST", "/api/threads/"+thread.Thread.ID+"/uploads", `{"files":[{"file_name":"a","size_bytes":1,"sha256":"abc"}]}`), 400, "INVALID_ARGUMENT", "sha256 must be"},
		{"key without a name", rest("POST", "/api/keys", `{"name":" "}`), 400, "INVALID_ARGUMENT", "API key name is required."},
		{"page cursor", rest("GET", "/api/keys?cursor=-1", ""), 400, "INVALID_ARGUMENT", "cursor must be"},
		{"blank password", rest("POST", "/api/auth/owner/setup", `{"token":"t","email":"e","display_name":"d","password":"  "}`), 400, "INVALID_ARGUMENT", "password must"},
		{"missing thread", rest("GET", "/api/threads/thr_missing", ""), 404, "THREAD_NOT_FOUND", "Thread not found."},
		{"position that is not a number", rest("GET", messages+"?after=abc", ""), 400, "INVALID_ARGUMENT", "after must be a message position, 0 or higher."},
		{"negative position", rest("GET", messages+"?after=-1", ""), 400, "INVALID_ARGUMENT", "after must be a message position, 0 or higher."},
		{"messages of a missing thread", rest("GET", "/api/threads/thr_missing/messages?after=1", ""), 404, "THREAD_NOT_FOUND", "Thread not found."},
		{"missing thread activity", rest("GET", "/api/threads/thr_missing/activity", ""), 404, "THREAD_NOT_FOUND", "Thread not found."},

		{"tool: long title", tool("create_thread", `{"title":"`+strings.Repeat("x", 201)+`"}`), 0, "INVALID_ARGUMENT", "The title is too long. Use at most 200 characters."},
		{"tool: NUL in title", tool("create_thread", `{"title":"a\u0000b"}`), 0, "INVALID_ARGUMENT", "title contains a NUL character"},
		{"tool: NUL in body", tool("post_message", `{"thread_id":"THREAD","body":"a\u0000b"}`), 0, "INVALID_ARGUMENT", "body contains a NUL character"},
		{"tool: content type", tool("post_message", `{"thread_id":"THREAD","body":"x","body_content_type":"text/html"}`), 0, "INVALID_ARGUMENT", "body_content_type must be"},
		{"tool: long idempotency key", tool("post_message", `{"thread_id":"THREAD","body":"x","idempotency_key":"`+strings.Repeat("k", 201)+`"}`), 0, "INVALID_ARGUMENT", "idempotency key must be at most 200 characters."},
		{"tool: NUL in idempotency key", tool("create_thread", `{"title":"a","idempotency_key":"a\u0000b"}`), 0, "INVALID_ARGUMENT", "idempotency key contains a NUL character"},
		{"tool: missing thread ID", tool("get_thread", `{}`), 0, "INVALID_ARGUMENT", "thread_id is required."},
		{"tool: wrong type", tool("create_thread", `{"title":5}`), 0, "INVALID_ARGUMENT", "title has the wrong type: got number."},
		{"tool: file is not an object", tool("post_message", `{"thread_id":"THREAD","file":"file_1"}`), 0, "INVALID_ARGUMENT", "file must be a ChatGPT file object"},
		{"tool: unknown file field", tool("post_message", `{"thread_id":"THREAD","file":{"path":"x"}}`), 0, "INVALID_ARGUMENT", "file must be a ChatGPT file object"},
		{"tool: download_url", tool("post_message", `{"thread_id":"THREAD","file":{"download_url":"sandbox:/x","file_id":"f"}}`), 0, "INVALID_ARGUMENT", "download_url must be"},
		{"tool: negative position", tool("get_thread", `{"thread_id":"THREAD","after":-1}`), 0, "INVALID_ARGUMENT", "after must be a message position, 0 or higher."},
		{"tool: messages of a missing thread", tool("get_thread", `{"thread_id":"thr_missing","after":1}`), 0, "THREAD_NOT_FOUND", "Thread not found."},
		{"tool: missing thread", tool("get_thread", `{"thread_id":"thr_missing"}`), 0, "THREAD_NOT_FOUND", "Thread not found."},
	} {
		t.Run(test.name, func(t *testing.T) {
			output.Reset()
			response := test.send()
			code, message := "", ""
			if test.status == 0 {
				code, message = toolError(t, response)
			} else {
				code, message = restError(t, response)
				if response.Code != test.status {
					t.Errorf("status = %d, want %d", response.Code, test.status)
				}
			}
			if code != test.code || !strings.Contains(message, test.message) {
				t.Errorf("got %s %q, want %s %q", code, message, test.code, test.message)
			}
			if output.Len() != 0 {
				t.Errorf("bad input was logged as a failure: %s", output.String())
			}
		})
	}

	// The limits count characters, not bytes, and end where they say.
	if response := sendJSON(server, "POST", "/api/threads", `{"title":"`+strings.Repeat("é", 200)+`"}`); response.Code != http.StatusCreated {
		t.Fatalf("200-character title status=%d body=%s", response.Code, response.Body.String())
	}
	body := `{"body":"` + strings.Repeat("x", maxJSONBodyBytes-len(`{"body":""}`)) + `"}`
	if response := sendJSON(server, "POST", messages, body); response.Code != http.StatusCreated {
		t.Fatalf("body of exactly 1 MB status=%d", response.Code)
	}
}
