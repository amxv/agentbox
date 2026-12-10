package oauth

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	ChatGPTClientID    = "https://chatgpt.com/oauth/client.json"
	ChatGPTRedirectURI = "https://chatgpt.com/connector_platform_oauth_redirect"
	// Native CLI identities publish port-free loopback callbacks. Each login
	// adds its local listener port, which loopback matching accepts.
	ClaudeCodeClientID = "https://claude.ai/oauth/claude-code-client-metadata"
	CodexClientID      = "https://chatgpt.com/oauth/codex/client.json"
	// Claude on the web, Desktop, mobile, and Cowork share one hosted identity
	// whose authorization response returns to Anthropic's fixed HTTPS callback.
	ClaudeAIClientID    = "https://claude.ai/oauth/mcp-oauth-client-metadata"
	ClaudeAIRedirectURI = "https://claude.ai/api/mcp/auth_callback"
)

// metadataClient is one exact Client ID Metadata Document this server may
// fetch. The ID is the only URL fetched, Host is the only dial destination, and
// Redirects is the complete callback allowlist; documents cannot widen it.
type metadataClient struct {
	ID        string
	Name      string
	Host      string
	Redirects []string
}

var metadataClients = []metadataClient{
	{ID: ChatGPTClientID, Name: "ChatGPT", Host: "chatgpt.com", Redirects: []string{ChatGPTRedirectURI}},
	{ID: ClaudeCodeClientID, Name: "Claude Code", Host: "claude.ai", Redirects: []string{"http://localhost/callback", "http://127.0.0.1/callback"}},
	{ID: ClaudeAIClientID, Name: "Claude", Host: "claude.ai", Redirects: []string{ClaudeAIRedirectURI}},
	{ID: CodexClientID, Name: "Codex", Host: "chatgpt.com", Redirects: []string{"http://127.0.0.1/callback", "http://localhost/callback"}},
}

type metadataCacheEntry struct {
	client     *Client
	until      time.Time
	retryAfter time.Time
}

// pinnedClient returns a pinned metadata-document identity. All pinned
// identities are always enabled: they are the assistants agentbox exists for.
func pinnedClient(id string) (metadataClient, bool) {
	for _, client := range metadataClients {
		if client.ID == id {
			return client, true
		}
	}
	return metadataClient{}, false
}

// Client is a pinned metadata-document client or a dynamically registered one.
type Client struct {
	ID           string   `json:"client_id"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	// SecretHash is set only for a confidential registered client. It is never
	// read from JSON.
	SecretHash string `json:"-"`
}

// allowsRedirect is exact for HTTPS callbacks. A registered port-free loopback
// callback also matches the same callback with a login-time port (RFC 8252).
func (c Client) allowsRedirect(redirect string) bool {
	for _, allowed := range c.RedirectURIs {
		if redirect == allowed || loopbackRedirectMatches(allowed, redirect) {
			return true
		}
	}
	return false
}

// Token redemption relies on the immutable client binding established by a
// validated authorization and the user's consent. It does not re-fetch a
// public metadata URL before proving a code or refresh token.
func (s *Server) tokenClient(ctx context.Context, id string) (Client, error) {
	if !boundedText(id, 512) {
		return Client{}, errNotFound
	}
	if pinned, ok := pinnedClient(id); ok {
		return Client{ID: pinned.ID, Name: pinned.Name, RedirectURIs: append([]string(nil), pinned.Redirects...)}, nil
	}
	if strings.HasPrefix(id, dynamicClientPrefix) {
		return s.dynamicClient(ctx, id)
	}
	return Client{}, errNotFound
}

func (s *Server) dynamicClient(ctx context.Context, id string) (Client, error) {
	found, err := s.store.FindOAuthClient(ctx, id, s.now())
	if err != nil {
		return Client{}, errUnavailable
	}
	if found == nil {
		return Client{}, errNotFound
	}
	return Client{ID: found.ID, Name: found.Name, RedirectURIs: append([]string(nil), found.RedirectURIs...), SecretHash: found.SecretHash}, nil
}

// resolveClient is used when a new authorization starts. Pinned metadata
// documents are fetched (and cached) here, so a client that has narrowed or
// withdrawn its callbacks cannot start a new grant with the old ones.
func (s *Server) resolveClient(ctx context.Context, id string) (Client, error) {
	if !boundedText(id, 512) {
		return Client{}, errNotFound
	}
	if strings.HasPrefix(id, dynamicClientPrefix) {
		return s.dynamicClient(ctx, id)
	}
	pinned, ok := pinnedClient(id)
	if !ok {
		return Client{}, errNotFound
	}
	// The pinned endpoints are the entire allowlist. Never fetch a request-provided
	// URL, logo, client_uri, jwks_uri, or redirect and never follow HTTP redirects.
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.metadataCache == nil {
		s.metadataCache = map[string]metadataCacheEntry{}
	}
	entry := s.metadataCache[pinned.ID]
	if entry.client != nil && s.now().Before(entry.until) {
		return *entry.client, nil
	}
	if s.now().Before(entry.retryAfter) {
		return Client{}, errUnavailable
	}
	success := false
	defer func() {
		if !success {
			s.metadataCache[pinned.ID] = metadataCacheEntry{retryAfter: s.now().Add(5 * time.Second)}
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pinned.ID, nil)
	if err != nil {
		return Client{}, err
	}
	req.Header.Set("Accept", "application/json")
	response, err := s.clientHTTP.Do(req)
	if err != nil {
		return Client{}, errUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Client{}, errors.New("client metadata unavailable")
	}
	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return Client{}, errors.New("invalid client metadata media type")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 32769))
	if err != nil || len(data) > 32768 {
		return Client{}, errors.New("client metadata exceeds limit")
	}
	var metadata struct {
		Client
		AuthMethods []string `json:"token_endpoint_auth_methods_supported"`
		AuthMethod  string   `json:"token_endpoint_auth_method"`
		Grants      []string `json:"grant_types"`
		Responses   []string `json:"response_types"`
	}
	if strictJSON(data, &metadata) != nil || metadata.ID != pinned.ID || metadata.Name != pinned.Name || len(metadata.RedirectURIs) == 0 || len(metadata.RedirectURIs) > 8 {
		return Client{}, errors.New("invalid pinned client metadata")
	}
	var exact map[string]json.RawMessage
	if json.Unmarshal(data, &exact) != nil || exact["client_id"] == nil || exact["client_name"] == nil || exact["redirect_uris"] == nil || exact["grant_types"] == nil || exact["response_types"] == nil {
		return Client{}, errors.New("client metadata requires exact member names")
	}
	if exact["token_endpoint_auth_methods_supported"] == nil && exact["token_endpoint_auth_method"] == nil {
		return Client{}, errors.New("client metadata requires an authentication method")
	}
	for name := range exact {
		for _, canonical := range []string{"client_id", "client_name", "redirect_uris", "grant_types", "response_types", "token_endpoint_auth_method", "token_endpoint_auth_methods_supported"} {
			if name != canonical && foldedJSONName(name) == foldedJSONName(canonical) {
				return Client{}, errors.New("client metadata requires exact member names")
			}
		}
	}
	// The current plural field expresses capability, not a preference. We support
	// only its public-client intersection, even if legacy singular prefers JWT.
	methods := metadata.AuthMethods
	if len(methods) == 0 {
		methods = []string{metadata.AuthMethod}
	}
	if !contains(methods, "none") || !contains(metadata.Grants, "authorization_code") || !contains(metadata.Grants, "refresh_token") || !contains(metadata.Responses, "code") {
		return Client{}, errors.New("pinned client metadata does not support the configured public-client flow")
	}
	// Every published callback must already be pinned, compared byte for byte.
	// The usable set is the pinned callbacks the document still publishes.
	for _, redirect := range metadata.RedirectURIs {
		if !contains(pinned.Redirects, redirect) {
			return Client{}, errors.New("unexpected pinned client redirect URI")
		}
	}
	client := Client{ID: pinned.ID, Name: pinned.Name}
	for _, redirect := range pinned.Redirects {
		if contains(metadata.RedirectURIs, redirect) {
			client.RedirectURIs = append(client.RedirectURIs, redirect)
		}
	}
	// A bounded cache never extends stale metadata after a retrieval failure.
	// no-store/no-cache causes the document to be revalidated on the next request.
	ttl := 5 * time.Minute
	cacheControl := strings.ToLower(response.Header.Get("Cache-Control"))
	if strings.Contains(cacheControl, "no-store") || strings.Contains(cacheControl, "no-cache") {
		ttl = 0
	}
	for _, directive := range strings.Split(cacheControl, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(directive), "=")
		if ok && name == "max-age" {
			if age, err := time.ParseDuration(strings.Trim(value, "\"") + "s"); err == nil && age >= 0 && age < ttl {
				ttl = age
			}
		}
	}
	cached := client
	cached.RedirectURIs = append([]string(nil), client.RedirectURIs...)
	s.metadataCache[pinned.ID] = metadataCacheEntry{client: &cached, until: s.now().Add(ttl)}
	success = true
	return client, nil
}

func metadataHTTPClient(test *http.Client) *http.Client {
	var client http.Client
	if test != nil {
		client = *test
	} else {
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		client.Transport = &http.Transport{
			Proxy:                  nil,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    3 * time.Second,
			ResponseHeaderTimeout:  3 * time.Second,
			MaxResponseHeaderBytes: 16 * 1024,
			MaxConnsPerHost:        2,
			IdleConnTimeout:        time.Minute,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(address)
				if err != nil || !metadataHost(host) || port != "443" {
					return nil, errors.New("unapproved client metadata destination")
				}
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil || len(ips) == 0 || len(ips) > 32 {
					return nil, errors.New("client metadata DNS unavailable")
				}
				for _, ip := range ips {
					if !metadataPublicIP(ip) {
						return nil, errors.New("private client metadata destination")
					}
				}
				for _, ip := range ips {
					if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
						return conn, nil
					}
				}
				return nil, errors.New("client metadata connection unavailable")
			},
		}
	}
	client.Timeout = 5 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("client metadata redirects denied") }
	return &client
}

// metadataHost permits only the fixed hosts of pinned metadata documents.
func metadataHost(host string) bool {
	for _, client := range metadataClients {
		if host == client.Host {
			return true
		}
	}
	return false
}

func metadataPublicIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return true
}
