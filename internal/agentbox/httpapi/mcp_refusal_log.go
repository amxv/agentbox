package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"agentbox/internal/agentbox/oauth"
)

// logMCPRefusal records why an MCP request got a 401. Assistants call from
// their provider's servers, so a connector left on a dead credential cannot be
// traced to its owner any other way. The fingerprint is the start of the stored
// token hash, enough to find the key's row; the credential is never logged.
func logMCPRefusal(r *http.Request, bearer string) {
	source, secret := "none", ""
	if bearer != "" {
		source, secret = "header", bearer
	} else if key := r.URL.Query().Get("key"); key != "" {
		// Connectors made before OAuth carry their key in the URL.
		source, secret = "url", key
	}
	fingerprint := "-"
	// Only random secrets that agentbox issued are safe to fingerprint.
	if strings.HasPrefix(secret, "agb_") || strings.HasPrefix(secret, oauth.AccessTokenPrefix) {
		sum := sha256.Sum256([]byte(secret))
		fingerprint = hex.EncodeToString(sum[:6])
	}
	log.Printf("mcp request refused: credential=%s fingerprint=%s client=%q", source, fingerprint, mcpClientName(r))
}

// mcpClientName returns the name an initialize request gives for its client.
func mcpClientName(r *http.Request) string {
	var message struct {
		Params struct {
			ClientInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		} `json:"params"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&message) != nil {
		return ""
	}
	name := strings.TrimSpace(message.Params.ClientInfo.Name + " " + message.Params.ClientInfo.Version)
	return name[:min(len(name), 100)]
}
