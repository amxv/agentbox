// Package oauth is agentbox's built-in OAuth 2.1 authorization server for its
// MCP endpoint. Users sign in with their agentbox account, approve an
// assistant once, and the assistant receives short-lived access tokens for
// /api/mcp. All state lives in the agentbox database, which decides every
// request for data. Access tokens are also signed so that the MCP handshake
// needs no query; the caller derives that key from a secret it already has, so
// a fork needs no extra secrets or services.
package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"agentbox/internal/agentbox/types"
)

const (
	// AccessTTL is the access-token lifetime. Every refresh is a database write
	// that can wake a suspended database, so it is hours, not minutes. Revoking
	// a grant does not wait for it: the database is checked for all data.
	AccessTTL = 8 * time.Hour
	// RefreshTTL is how long an unused grant lives. Every refresh renews it.
	RefreshTTL = 30 * 24 * time.Hour
	CodeTTL    = 5 * time.Minute
	// RefreshReuseGrace lets clients that share one stored refresh token, such
	// as parallel CLI processes, refresh at the same moment without the second
	// request counting as replay. Reuse after it revokes the grant.
	RefreshReuseGrace = 60 * time.Second

	// Scope is the only scope: calling every agentbox MCP tool as the user.
	Scope = "mcp"

	ResourcePath            = "/api/mcp"
	BasePath                = "/api/oauth/"
	AuthorizationServerPath = "/api/oauth/authorization-server"
	ProtectedResourcePath   = "/api/oauth/protected-resource"
	AuthorizePath           = "/api/oauth/authorize"
	TokenPath               = "/api/oauth/token"
	RegisterPath            = "/api/oauth/register"
	RevokePath              = "/api/oauth/revoke"
	AssetsPath              = "/api/oauth/assets/"

	// The dashboard rewrites these public discovery URLs to the paths above.
	WellKnownAuthorizationServer = "/.well-known/oauth-authorization-server"
	WellKnownProtectedResource   = "/.well-known/oauth-protected-resource" + ResourcePath

	AccessTokenPrefix  = "agoa_"
	RefreshTokenPrefix = "agor_"
)

// Config binds the server to one trusted public origin: the dashboard origin
// users sign in on. An empty Issuer disables OAuth.
type Config struct {
	Issuer      string
	ServiceName string
	// SigningKey signs access tokens. Without one, no token proves anything by
	// itself and the database checks every request.
	SigningKey []byte
	// DCRRedirectHosts extends the built-in HTTPS callback hosts accepted by
	// dynamic client registration. Loopback callbacks are always accepted.
	DCRRedirectHosts []string
	// HTTPClient is a test seam; production uses a public-address-only client.
	HTTPClient *http.Client
}

// Session is the signed-in dashboard user approving a connection. Secret is
// the session cookie value; it keys the consent form's CSRF token.
type Session struct {
	Secret      string
	UserID      string
	DisplayName string
	Email       string
}

// SessionFunc returns the request's signed-in user, or nil.
type SessionFunc func(*http.Request) (*Session, error)

type Server struct {
	config        Config
	store         Store
	session       SessionFunc
	now           func() time.Time
	clientHTTP    *http.Client
	clientMu      sync.Mutex
	metadataCache map[string]metadataCacheEntry
}

func New(config Config, store Store, session SessionFunc) *Server {
	config.Issuer = strings.TrimRight(strings.TrimSpace(config.Issuer), "/")
	if strings.TrimSpace(config.ServiceName) == "" {
		config.ServiceName = "Agentbox"
	}
	hosts := []string{}
	for _, host := range config.DCRRedirectHosts {
		host = strings.TrimSpace(host)
		if host != "" && host == strings.ToLower(host) && !strings.ContainsAny(host, "/:@") && validRedirect("https://"+host+"/") {
			hosts = append(hosts, host)
		}
	}
	config.DCRRedirectHosts = hosts
	return &Server{config: config, store: store, session: session, now: time.Now, clientHTTP: metadataHTTPClient(config.HTTPClient)}
}

// Enabled reports whether a trusted public origin is configured.
func (s *Server) Enabled() bool { return s.config.Issuer != "" }

// Resource is the canonical MCP resource identifier (RFC 8707).
func (s *Server) Resource() string { return s.config.Issuer + ResourcePath }

// ResourceMetadataURL is the RFC 9728 metadata URL for the MCP resource.
func (s *Server) ResourceMetadataURL() string {
	return s.config.Issuer + WellKnownProtectedResource
}

// Challenge returns the WWW-Authenticate value for a 401 from the MCP
// endpoint, pointing clients at the resource metadata. It is empty when
// OAuth is disabled.
func (s *Server) Challenge(invalidToken bool) string {
	if !s.Enabled() {
		return ""
	}
	challenge := `Bearer resource_metadata="` + s.ResourceMetadataURL() + `", scope="` + Scope + `"`
	if invalidToken {
		challenge = `Bearer error="invalid_token", resource_metadata="` + s.ResourceMetadataURL() + `", scope="` + Scope + `"`
	}
	return challenge
}

// tokenAuthMethods lists public-client authentication first: Claude only uses a
// client ID metadata document when "none" is advertised. The secret methods
// exist only for confidential clients created by dynamic registration.
var tokenAuthMethods = []string{"none", "client_secret_basic", "client_secret_post"}

func (s *Server) authorizationServerMetadata() map[string]any {
	return map[string]any{
		"issuer":                                         s.config.Issuer,
		"authorization_endpoint":                         s.config.Issuer + AuthorizePath,
		"token_endpoint":                                 s.config.Issuer + TokenPath,
		"registration_endpoint":                          s.config.Issuer + RegisterPath,
		"revocation_endpoint":                            s.config.Issuer + RevokePath,
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          tokenAuthMethods,
		"revocation_endpoint_auth_methods_supported":     tokenAuthMethods,
		"scopes_supported":                               []string{Scope},
		"authorization_response_iss_parameter_supported": true,
		"client_id_metadata_document_supported":          true,
	}
}

func (s *Server) protectedResourceMetadata() map[string]any {
	return map[string]any{
		"resource":                 s.Resource(),
		"resource_name":            s.config.ServiceName,
		"authorization_servers":    []string{s.config.Issuer},
		"scopes_supported":         []string{Scope},
		"bearer_methods_supported": []string{"header"},
	}
}

// ServeHTTP serves every route under BasePath.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, AssetsPath) {
		serveAsset(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if !s.Enabled() {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	switch r.URL.Path {
	case AuthorizationServerPath, ProtectedResourcePath:
		if !getOnly(w, r) {
			return
		}
		// Discovery changes only with a deployment.
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.URL.Path == AuthorizationServerPath {
			writeJSON(w, http.StatusOK, s.authorizationServerMetadata())
		} else {
			writeJSON(w, http.StatusOK, s.protectedResourceMetadata())
		}
	case AuthorizePath:
		switch r.Method {
		case http.MethodGet:
			s.beginAuthorization(w, r)
		case http.MethodPost:
			s.decideAuthorization(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			oauthError(w, http.StatusMethodNotAllowed, "invalid_request")
		}
	case TokenPath:
		s.token(w, r)
	case RegisterPath:
		s.register(w, r)
	case RevokePath:
		s.revoke(w, r)
	default:
		oauthError(w, http.StatusNotFound, "not_found")
	}
}

// authorizationRequest contains only validated data.
type authorizationRequest struct {
	ClientID    string
	ClientName  string
	RedirectURI string
	State       string
	Challenge   string
	Scopes      []string
}

// parseAuthorization validates an authorization request query. Errors found
// before the client and its exact callback are known return pageErr and are
// shown in the browser; later errors return callbackErr, an OAuth error code
// for the client's callback (RFC 6749 section 4.1.2.1).
func (s *Server) parseAuthorization(ctx context.Context, raw string) (a authorizationRequest, callbackErr string, pageErr error) {
	params, err := url.ParseQuery(raw)
	if err != nil || len(raw) > 8192 || !singleValues(params) {
		return a, "", errInvalidRequest
	}
	client, err := s.resolveClient(ctx, params.Get("client_id"))
	if err != nil {
		return a, "", err
	}
	if !client.allowsRedirect(params.Get("redirect_uri")) {
		return a, "", errNotFound
	}
	a = authorizationRequest{ClientID: client.ID, ClientName: client.Name, RedirectURI: params.Get("redirect_uri"), State: params.Get("state"), Challenge: params.Get("code_challenge")}
	if a.State != "" && !boundedText(a.State, 1024) {
		return a, "invalid_request", nil
	}
	if params.Get("response_type") != "code" {
		return a, "unsupported_response_type", nil
	}
	if resource := params.Get("resource"); resource != "" && resource != s.Resource() {
		return a, "invalid_target", nil
	}
	if params.Get("code_challenge_method") != "S256" || !validOpaque(a.Challenge) {
		return a, "invalid_request", nil
	}
	if mode := params.Get("response_mode"); mode != "" && mode != "query" {
		return a, "invalid_request", nil
	}
	for _, forbidden := range []string{"request", "request_uri", "client_secret", "client_assertion", "client_assertion_type"} {
		if _, ok := params[forbidden]; ok {
			return a, "invalid_request", nil
		}
	}
	if a.Scopes, err = parseScopes(params.Get("scope")); err != nil {
		return a, "invalid_scope", nil
	}
	return a, "", nil
}

func (s *Server) beginAuthorization(w http.ResponseWriter, r *http.Request) {
	a, callbackErr, pageErr := s.parseAuthorization(r.Context(), r.URL.RawQuery)
	if pageErr != nil {
		s.authorizationPageError(w, pageErr)
		return
	}
	if callbackErr != "" {
		http.Redirect(w, r, s.authorizationRedirect(a, "error", callbackErr), http.StatusSeeOther)
		return
	}
	session, err := s.session(r)
	if err != nil {
		s.renderError(w, http.StatusServiceUnavailable, "Sign-in is temporarily unavailable. Try again in a moment.")
		return
	}
	if session == nil {
		next := AuthorizePath + "?" + r.URL.RawQuery
		http.Redirect(w, r, s.config.Issuer+"/login?next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	s.renderConsent(w, a, r.URL.RawQuery, *session)
}

func (s *Server) decideAuthorization(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != s.config.Issuer {
		s.renderError(w, http.StatusForbidden, "This approval did not come from this page. Start the connection again from your assistant.")
		return
	}
	form, ok := postForm(w, r)
	if !ok {
		s.renderError(w, http.StatusBadRequest, "The approval form was malformed.")
		return
	}
	session, err := s.session(r)
	if err != nil {
		s.renderError(w, http.StatusServiceUnavailable, "Sign-in is temporarily unavailable. Try again in a moment.")
		return
	}
	query := form.Get("request")
	if session == nil || !validCSRF(session.Secret, query, form.Get("csrf")) {
		s.renderError(w, http.StatusForbidden, "Your sign-in changed before you approved. Start the connection again from your assistant.")
		return
	}
	a, callbackErr, pageErr := s.parseAuthorization(r.Context(), query)
	if pageErr != nil {
		s.authorizationPageError(w, pageErr)
		return
	}
	if callbackErr != "" {
		continueToClient(w, s.authorizationRedirect(a, "error", callbackErr))
		return
	}
	switch form.Get("decision") {
	case "deny":
		continueToClient(w, s.authorizationRedirect(a, "error", "access_denied"))
	case "approve":
		redirect, err := s.approve(r.Context(), a, session.UserID)
		if err != nil {
			s.renderError(w, http.StatusServiceUnavailable, "The connection could not be saved. Try again in a moment.")
			return
		}
		continueToClient(w, redirect)
	default:
		s.renderError(w, http.StatusBadRequest, "Choose Approve or Deny.")
	}
}

func (s *Server) authorizationPageError(w http.ResponseWriter, err error) {
	if errors.Is(err, errUnavailable) || errors.Is(err, errRateLimited) {
		s.renderError(w, http.StatusServiceUnavailable, "The assistant's identity could not be checked right now. Try again in a moment.")
		return
	}
	s.renderError(w, http.StatusBadRequest, "This connection request is invalid: the app or its return address is not recognized.")
}

// approve stores the user's grant and a one-time code, and returns the
// client callback that carries the code.
func (s *Server) approve(ctx context.Context, a authorizationRequest, userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", errors.New("approval requires a signed-in user")
	}
	grantID, err := opaqueToken()
	if err != nil {
		return "", err
	}
	code, err := opaqueToken()
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	grant := types.OAuthGrant{ID: "oag_" + grantID[:22], UserID: userID, ClientID: a.ClientID, ClientName: a.ClientName, Resource: s.Resource(), Scopes: a.Scopes, CreatedAt: now, ExpiresAt: now.Add(RefreshTTL)}
	record := types.OAuthCode{Hash: hashSecret(code), GrantID: grant.ID, ClientID: a.ClientID, RedirectURI: a.RedirectURI, Resource: s.Resource(), Scopes: a.Scopes, Challenge: a.Challenge, ExpiresAt: now.Add(CodeTTL)}
	if err := s.store.CreateOAuthGrant(ctx, grant, record); err != nil {
		return "", err
	}
	return s.authorizationRedirect(a, "code", code), nil
}

func (s *Server) authorizationRedirect(a authorizationRequest, kind, value string) string {
	u, err := url.Parse(a.RedirectURI)
	if err != nil || !validCallback(a.RedirectURI) {
		return s.config.Issuer + "/"
	}
	q := u.Query()
	q.Set(kind, value)
	q.Set("iss", s.config.Issuer)
	if a.State != "" {
		q.Set("state", a.State)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// parseScopes reads a space-delimited scope parameter. An omitted scope means
// the full set, as RFC 6749 section 3.3 permits.
func parseScopes(value string) ([]string, error) {
	if value == "" {
		return []string{Scope}, nil
	}
	if len(value) > 1024 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\t\r\n") {
		return nil, errInvalidRequest
	}
	for _, scope := range strings.Split(value, " ") {
		if scope != Scope {
			return nil, errInvalidRequest
		}
	}
	return []string{Scope}, nil
}
