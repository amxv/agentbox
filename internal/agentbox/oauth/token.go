package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agentbox/internal/agentbox/types"
)

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	params, ok := tokenForm(w, r)
	if !ok {
		return
	}
	for _, key := range []string{"assertion", "username", "password"} {
		if params.Has(key) {
			oauthError(w, http.StatusBadRequest, "invalid_request")
			return
		}
	}
	client, ok := s.authenticateClient(w, r, params)
	if !ok {
		return
	}
	if resource := params.Get("resource"); params.Has("resource") && resource != s.Resource() {
		oauthError(w, http.StatusBadRequest, "invalid_target")
		return
	}
	switch params.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, params, client)
	case "refresh_token":
		s.exchangeRefresh(w, r, params, client)
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type")
	}
}

func (s *Server) exchangeCode(w http.ResponseWriter, r *http.Request, p url.Values, client Client) {
	code := p.Get("code")
	if !validOpaque(code) || !validVerifier(p.Get("code_verifier")) || !client.allowsRedirect(p.Get("redirect_uri")) || p.Has("refresh_token") || p.Has("scope") {
		oauthError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	now := s.now().UTC()
	// A public client ID proves nothing. Check the unpredictable code and PKCE
	// before consuming the one-time code.
	record, grant, err := s.store.FindOAuthCode(r.Context(), hashSecret(code), now)
	if err != nil {
		tokenStateError(w, err)
		return
	}
	if record == nil || grant == nil || record.ClientID != client.ID || grant.ClientID != client.ID || record.Resource != s.Resource() || record.RedirectURI != p.Get("redirect_uri") || !verifyPKCE(p.Get("code_verifier"), record.Challenge) {
		oauthError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	pair, access, refresh, err := newTokenPair(now)
	if err != nil {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	if err := s.store.RedeemOAuthCode(r.Context(), record.Hash, pair, now); err != nil {
		tokenStateError(w, err)
		return
	}
	tokenResponse(w, access, refresh, record.Scopes)
}

func (s *Server) exchangeRefresh(w http.ResponseWriter, r *http.Request, p url.Values, client Client) {
	refresh := p.Get("refresh_token")
	if !validToken(RefreshTokenPrefix, refresh) || p.Has("code") || p.Has("code_verifier") || p.Has("redirect_uri") {
		oauthError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	// The only scope is the full one, so a valid scope parameter can only
	// repeat the grant's scope; it never widens it.
	if p.Has("scope") {
		if _, err := parseScopes(p.Get("scope")); err != nil {
			oauthError(w, http.StatusBadRequest, "invalid_scope")
			return
		}
	}
	now := s.now().UTC()
	pair, access, next, err := newTokenPair(now)
	if err != nil {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	grant, err := s.store.RotateOAuthRefresh(r.Context(), hashSecret(refresh), client.ID, s.Resource(), pair, now, RefreshReuseGrace)
	if err != nil {
		tokenStateError(w, err)
		return
	}
	tokenResponse(w, access, next, grant.Scopes)
}

// authenticateClient identifies the client of a token or revocation request.
// A public client must not present a secret, and a confidential registered
// client must present exactly one valid secret. Client assertions are not
// supported and are never silently downgraded to public-client mode.
func (s *Server) authenticateClient(w http.ResponseWriter, r *http.Request, params url.Values) (Client, bool) {
	if params.Has("client_assertion") || params.Has("client_assertion_type") {
		oauthError(w, http.StatusBadRequest, "invalid_client")
		return Client{}, false
	}
	id, secret, basic, err := basicClientCredentials(r)
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Basic realm="agentbox"`)
		oauthError(w, http.StatusUnauthorized, "invalid_client")
		return Client{}, false
	}
	if basic {
		if params.Has("client_secret") || (params.Has("client_id") && params.Get("client_id") != id) {
			oauthError(w, http.StatusBadRequest, "invalid_request")
			return Client{}, false
		}
	} else {
		id = params.Get("client_id")
		secret = params.Get("client_secret")
	}
	client, err := s.tokenClient(r.Context(), id)
	if errors.Is(err, errUnavailable) {
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return Client{}, false
	}
	presented := basic || params.Has("client_secret")
	if err != nil || (client.SecretHash == "") == presented || (presented && !equalSecret(hashSecret(secret), client.SecretHash)) {
		if basic {
			w.Header().Set("WWW-Authenticate", `Basic realm="agentbox"`)
			oauthError(w, http.StatusUnauthorized, "invalid_client")
		} else {
			oauthError(w, http.StatusBadRequest, "invalid_client")
		}
		return Client{}, false
	}
	return client, true
}

func tokenResponse(w http.ResponseWriter, access, refresh string, scopes []string) {
	writeJSON(w, http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int64(AccessTTL / time.Second), "refresh_token": refresh, "scope": strings.Join(scopes, " ")})
}

// newTokenPair generates an access and refresh token and their stored hashes.
func newTokenPair(now time.Time) (types.OAuthTokenPair, string, string, error) {
	access, err := opaqueToken()
	if err != nil {
		return types.OAuthTokenPair{}, "", "", err
	}
	refresh, err := opaqueToken()
	if err != nil {
		return types.OAuthTokenPair{}, "", "", err
	}
	access = AccessTokenPrefix + access
	refresh = RefreshTokenPrefix + refresh
	return types.OAuthTokenPair{
		AccessHash:       hashSecret(access),
		AccessExpiresAt:  now.Add(AccessTTL),
		RefreshHash:      hashSecret(refresh),
		RefreshExpiresAt: now.Add(RefreshTTL),
	}, access, refresh, nil
}

// HashAccessToken returns the stored form of a well-formed access token, or
// false for anything else.
func HashAccessToken(token string) (string, bool) {
	if !validToken(AccessTokenPrefix, token) {
		return "", false
	}
	return hashSecret(token), true
}

// tokenForm reads a bounded form-encoded POST body with no query string and
// no repeated parameters, as the token and revocation endpoints require.
func tokenForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		oauthError(w, http.StatusMethodNotAllowed, "invalid_request")
		return nil, false
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Authorization")) > 1 {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return nil, false
	}
	params, ok := postForm(w, r)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return nil, false
	}
	return params, true
}

// postForm reads a bounded application/x-www-form-urlencoded body whose
// parameters each appear once.
func postForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		return nil, false
	}
	params, err := url.ParseQuery(string(body))
	if err != nil || !singleValues(params) {
		return nil, false
	}
	return params, true
}

func singleValues(values url.Values) bool {
	for name, value := range values {
		if name == "" || len(value) != 1 {
			return false
		}
	}
	return true
}

func getOnly(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	oauthError(w, http.StatusMethodNotAllowed, "invalid_request")
	return false
}

func oauthError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func tokenStateError(w http.ResponseWriter, err error) {
	if errors.Is(err, errRateLimited) {
		w.Header().Set("Retry-After", "60")
		oauthError(w, http.StatusTooManyRequests, "temporarily_unavailable")
		return
	}
	if errors.Is(err, types.ErrOAuthNotFound) || errors.Is(err, types.ErrOAuthReplay) || errors.Is(err, errNotFound) {
		oauthError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func hashSecret(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func equalSecret(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func opaqueToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", errors.New("secure randomness unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func validOpaque(value string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == 32 && len(value) == 43
}

func validToken(prefix, value string) bool {
	return strings.HasPrefix(value, prefix) && validOpaque(strings.TrimPrefix(value, prefix))
}

func validVerifier(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') && !strings.ContainsRune("-._~", c) {
			return false
		}
	}
	return true
}

func verifyPKCE(verifier, challenge string) bool {
	if !validVerifier(verifier) || !validOpaque(challenge) {
		return false
	}
	digest := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(digest[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) == 1
}
