package oauth

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"path"
	"strings"
)

//go:embed assets
var assets embed.FS

var pageTemplate = template.Must(template.ParseFS(assets, "assets/page.html"))

type page struct {
	Page        string
	Title       string
	Message     string
	ServiceName string
	Resource    string
	Request     authorizationRequest
	Query       string
	CSRF        string
	Loopback    bool
	User        Session
}

// csrfToken binds a consent form to the signed-in session and the exact
// authorization request it shows. Only a page that could read the session
// cookie, which is HttpOnly, can produce it.
func csrfToken(sessionSecret, query string) string {
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	_, _ = mac.Write([]byte("agentbox oauth consent\x00" + query))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func validCSRF(sessionSecret, query, presented string) bool {
	if sessionSecret == "" || query == "" || presented == "" {
		return false
	}
	return hmac.Equal([]byte(csrfToken(sessionSecret, query)), []byte(presented))
}

func (s *Server) renderConsent(w http.ResponseWriter, a authorizationRequest, query string, session Session) {
	callback, err := url.Parse(a.RedirectURI)
	if err != nil || !validCallback(a.RedirectURI) {
		s.renderError(w, http.StatusBadRequest, "This connection request is invalid.")
		return
	}
	// Browsers may apply form-action to the whole POST redirect chain. Permit
	// only the validated client's exact callback origin besides this page.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self' "+callback.Scheme+"://"+callback.Host)
	// no-referrer makes some browsers send Origin: null on the form POST, which
	// fails the exact origin check. same-origin keeps referrers private.
	w.Header().Set("Referrer-Policy", "same-origin")
	s.render(w, http.StatusOK, page{Page: "consent", Title: "Approve " + a.ClientName, Request: a, Query: query, CSRF: csrfToken(session.Secret, query), Loopback: isLoopbackCallback(a.RedirectURI), User: session})
}

func (s *Server) renderError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	s.render(w, status, page{Page: "error", Title: "This connection can't continue.", Message: message})
}

func (s *Server) render(w http.ResponseWriter, status int, p page) {
	p.ServiceName = s.config.ServiceName
	p.Resource = s.Resource()
	var body bytes.Buffer
	if err := pageTemplate.Execute(&body, p); err != nil {
		http.Error(w, "Unable to render page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}

var assetTypes = map[string]string{
	"app.css":                          "text/css; charset=utf-8",
	"icon.svg":                         "image/svg+xml",
	"fonts/fragment-mono.woff2":        "font/woff2",
	"fonts/hedvig-letters-serif.woff2": "font/woff2",
	"fonts/host-grotesk.woff2":         "font/woff2",
}

func serveAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, AssetsPath)
	contentType, ok := assetTypes[name]
	if !ok || path.Clean(name) != name || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

// continueToClient ends a consent form submission on this origin, then sends
// the browser to the client's callback with a Refresh navigation. Browsers
// apply the consent page's CSP form-action to every redirect that follows a
// form POST, so a 303 straight to a callback that itself redirects elsewhere
// (Google's account-linking callback does) is cancelled mid-chain and the
// client never receives the code.
func continueToClient(w http.ResponseWriter, target string) {
	escaped := template.HTMLEscapeString(target)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("Refresh", "0;url="+target)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=` + escaped + `"><title>Returning to your assistant</title><p>Returning to your assistant. <a href="` + escaped + `">Continue</a></p>`))
}
