package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"agentbox/internal/agentbox/types"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxHandshakeBody is far above any real handshake message.
const maxHandshakeBody = 64 * 1024

// handshakeMethods are the MCP methods whose answers are the same for every
// assistant and hold no user data. Assistants repeat them on every connection,
// some on a timer. server/discover opens protocol 2026-07-28 connections; the
// SDK does not speak that version yet and refuses it, and the client falls back.
var handshakeMethods = map[string]bool{
	"initialize":                true,
	"notifications/initialized": true,
	"ping":                      true,
	"tools/list":                true,
	"server/discover":           true,
}

// IsHandshake reports whether a request can be answered by the handshake
// handler. It leaves the request body readable. A POST qualifies only when
// every message in it is a handshake method; other HTTP methods carry no
// message and are refused by this stateless server whoever sends them.
func IsHandshake(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return true
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxHandshakeBody+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
	return err == nil && len(body) <= maxHandshakeBody && handshakeBody(body)
}

func handshakeBody(body []byte) bool {
	if !json.Valid(body) {
		return false
	}
	var messages []json.RawMessage
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("[")) {
		if err := json.Unmarshal(body, &messages); err != nil || len(messages) == 0 {
			return false
		}
	} else {
		messages = append(messages, body)
	}
	for _, raw := range messages {
		// The SDK decodes with the same function, so both see the same method.
		message, err := jsonrpc.DecodeMessage(raw)
		if err != nil {
			return false
		}
		request, ok := message.(*jsonrpc.Request)
		if !ok || !handshakeMethods[request.Method] {
			return false
		}
	}
	return true
}

// NewHandshakeHandler serves the MCP handshake and the public tool list. It has
// no user and no service, so it cannot reach the database, and it refuses every
// other method even if IsHandshake was not consulted.
func NewHandshakeHandler() http.Handler {
	return streamableHandler(func() *mcp.Server {
		server := New(types.AuthContext{}, nil)
		server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
				if !handshakeMethods[method] {
					return nil, fmt.Errorf("%s requires authentication", method)
				}
				return next(ctx, method, request)
			}
		})
		return server
	})
}
