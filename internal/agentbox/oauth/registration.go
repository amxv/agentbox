package oauth

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agentbox/internal/agentbox/types"
)

const (
	dynamicClientPrefix = "dcr_"
	// DynamicClientTTL bounds how long a registered client exists. It is longer
	// than a grant, so a client never outlives the grants issued to it unnoticed.
	DynamicClientTTL = 180 * 24 * time.Hour
	// registrationLimit bounds registrations per hour across the deployment.
	registrationLimit = 60
)

// defaultDCRRedirectHosts are the HTTPS callback hosts of assistants that
// register dynamically instead of publishing a client metadata document that
// agentbox pins. Gemini's connected apps return to Google's account-linking
// hosts; Meta's Muse returns to agent.meta.ai; Grok returns to grok.com, and
// Grok Bot to cursor.com, whose connectors it uses.
var defaultDCRRedirectHosts = []string{
	"oauth-redirect.googleusercontent.com",
	"oauth-redirect-sandbox.googleusercontent.com",
	"oauth-redirect-test.googleusercontent.com",
	"agent.meta.ai",
	"grok.com",
	"www.cursor.com",
}

func (c Config) dcrRedirectAllowed(raw string) bool {
	if !validRedirect(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Port() != "" {
		return false
	}
	host := u.Hostname()
	return contains(defaultDCRRedirectHosts, host) || contains(c.DCRRedirectHosts, host)
}

type registrationRequest struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
}

func registrationError(w http.ResponseWriter, code, description string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}

// register implements a deliberately narrow RFC 7591 endpoint. It exists for
// assistants that cannot use a pinned client metadata document. Every callback
// must be a loopback address or an HTTPS host on the allowlist, registered
// clients are capped and expire, and nothing in the request is ever fetched.
// A registration grants nothing: a user still signs in and approves.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		oauthError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || r.URL.RawQuery != "" {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	var req registrationRequest
	if strictJSON(body, &req) != nil {
		registrationError(w, "invalid_client_metadata", "Registration metadata must be one JSON object.")
		return
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > 8 {
		registrationError(w, "invalid_redirect_uri", "Between 1 and 8 redirect_uris are required.")
		return
	}
	registered := make([]string, 0, len(req.RedirectURIs))
	accepted := make([]string, 0, len(req.RedirectURIs))
	for _, raw := range req.RedirectURIs {
		if customScheme(raw) {
			// Grok Bot names the callback of a desktop app beside the ones it
			// uses. Any app can claim such a scheme, so it is never registered.
			continue
		}
		if base, ok := loopbackRedirectBase(raw); ok {
			// RFC 8252: a native client may use any port at login time.
			if !contains(registered, base) {
				registered = append(registered, base)
			}
			accepted = append(accepted, raw)
			continue
		}
		if !s.config.dcrRedirectAllowed(raw) {
			host := ""
			if u, err := url.Parse(raw); err == nil {
				host = u.Hostname()
			}
			registrationError(w, "invalid_redirect_uri", "Callback host "+boundedHost(host)+" is not accepted. Add it to AGENTBOX_OAUTH_DCR_REDIRECT_HOSTS if you trust this assistant.")
			return
		}
		if !contains(registered, raw) {
			registered = append(registered, raw)
		}
		accepted = append(accepted, raw)
	}
	if len(registered) == 0 {
		registrationError(w, "invalid_redirect_uri", "At least one HTTPS or loopback redirect URI is required.")
		return
	}
	method := req.TokenEndpointAuthMethod
	if method == "" {
		method = "client_secret_basic" // RFC 7591 section 2 default
	}
	if !contains(tokenAuthMethods, method) {
		registrationError(w, "invalid_client_metadata", "token_endpoint_auth_method must be none, client_secret_basic, or client_secret_post.")
		return
	}
	for _, grant := range req.GrantTypes {
		if grant != "authorization_code" && grant != "refresh_token" {
			registrationError(w, "invalid_client_metadata", "Only authorization_code and refresh_token grants are supported.")
			return
		}
	}
	if len(req.GrantTypes) > 0 && !contains(req.GrantTypes, "authorization_code") {
		registrationError(w, "invalid_client_metadata", "grant_types must include authorization_code.")
		return
	}
	if len(req.ResponseTypes) > 0 && (len(req.ResponseTypes) != 1 || req.ResponseTypes[0] != "code") {
		registrationError(w, "invalid_client_metadata", "response_types must be [\"code\"].")
		return
	}
	name := strings.TrimSpace(req.ClientName)
	if !boundedText(name, 128) {
		name = "Registered client"
	}
	if err := s.allowRegistration(r.Context()); err != nil {
		tokenStateError(w, err)
		return
	}
	id, err := opaqueToken()
	if err != nil {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	now := s.now().UTC()
	client := types.OAuthClient{ID: dynamicClientPrefix + id, Name: name, RedirectURIs: registered, CreatedAt: now, ExpiresAt: now.Add(DynamicClientTTL)}
	secret := ""
	if method != "none" {
		if secret, err = opaqueToken(); err != nil {
			oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
			return
		}
		client.SecretHash = hashSecret(secret)
	}
	if err := s.store.CreateOAuthClient(r.Context(), client); err != nil {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	response := map[string]any{
		"client_id": client.ID, "client_id_issued_at": now.Unix(), "client_name": name,
		"redirect_uris": accepted, "token_endpoint_auth_method": method,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
	}
	if secret != "" {
		response["client_secret"] = secret
		response["client_secret_expires_at"] = now.Add(DynamicClientTTL).Unix()
	}
	writeJSON(w, http.StatusCreated, response)
}

// customScheme reports a callback that opens an app by a scheme of its own.
func customScheme(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme != "" && u.Scheme != "https" && u.Scheme != "http"
}

func boundedHost(host string) string {
	if !boundedText(host, 253) || strings.ContainsAny(host, "<>\"'&") {
		return "(invalid)"
	}
	return host
}

func (s *Server) allowRegistration(ctx context.Context) error {
	count, err := s.store.CountOAuthClientsSince(ctx, s.now().Add(-time.Hour))
	if err != nil {
		return errUnavailable
	}
	if count >= registrationLimit {
		return errRateLimited
	}
	return nil
}

// basicClientCredentials reads RFC 6749 section 2.3.1 HTTP Basic client
// credentials. present is false when no Authorization header was sent.
func basicClientCredentials(r *http.Request) (id, secret string, present bool, err error) {
	values := r.Header.Values("Authorization")
	if len(values) == 0 {
		return "", "", false, nil
	}
	invalid := errors.New("invalid client authentication")
	scheme, value, ok := strings.Cut(values[0], " ")
	if len(values) != 1 || !ok || !strings.EqualFold(scheme, "Basic") {
		return "", "", true, invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(value))
	if err != nil || len(raw) > 2048 {
		return "", "", true, invalid
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	if !ok {
		return "", "", true, invalid
	}
	id, err1 := url.QueryUnescape(user)
	secret, err2 := url.QueryUnescape(pass)
	if err1 != nil || err2 != nil || id == "" || secret == "" {
		return "", "", true, invalid
	}
	return id, secret, true, nil
}

// revoke implements RFC 7009. Revoking either token of a grant revokes the
// whole grant. The response is 200 whether or not the token was known, so the
// endpoint cannot be used to probe for valid tokens.
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	params, ok := tokenForm(w, r)
	if !ok {
		return
	}
	client, ok := s.authenticateClient(w, r, params)
	if !ok {
		return
	}
	token := params.Get("token")
	if token == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	hash, known := HashAccessToken(token)
	if validRefreshToken(token) {
		hash, known = hashSecret(token), true
	}
	if known {
		if err := s.store.RevokeOAuthToken(r.Context(), hash, client.ID); err != nil && !errors.Is(err, types.ErrOAuthNotFound) {
			oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}
