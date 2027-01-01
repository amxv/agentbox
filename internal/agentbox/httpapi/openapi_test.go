package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
	"agentbox/internal/agentbox/oauth"
)

const openAPIFile = "../../../apps/dashboard/public/openapi.json"

// needsDashboard lists the routes that are left out of the OpenAPI file because
// they refuse an API key: they need a signed-in dashboard, or the admin key of
// the deployment. The test checks that they do refuse it. An entry that ends in
// a slash covers everything under it.
var needsDashboard = []string{
	"POST /api/me/read-all",
	"GET /api/threads/{thread_id}/display-preference",
	"PATCH /api/threads/{thread_id}/display-preference",
	"GET /api/push/config",
	"POST /api/push/subscriptions",
	"DELETE /api/push/subscriptions",
	"GET /api/push/settings",
	"PATCH /api/push/settings",
	"POST /api/push/test",
	"GET /api/push/pending",
	"/api/auth/cli/authorize",
	"/api/onboarding",
	"/api/onboarding/",
	"/api/oauth/grants",
	"/api/oauth/grants/",
	"PUT /api/oauth/grants/{grant_id}/name",
	"/api/owner/",
	"/api/admin/",
}

// signsIn lists the routes that are left out because they are steps of signing
// in or out, and an API key plays no part in them.
var signsIn = []string{
	"/api/auth/login",
	"/api/auth/logout",
	"/api/auth/owner/setup",
	"/api/auth/invitations/",
	"/api/auth/password-reset/",
	"/api/auth/cli/exchange",
	oauth.BasePath,
}

var pathParameter = regexp.MustCompile(`\{[^}]+\}`)

func TestOpenAPIFileMatchesTheRoutes(t *testing.T) {
	documented := documentedRoutes(t)
	memory := &db.MemoryRepository{}
	server := errorTestServer(t, memory, memory)
	server.cfg.AdminKey = "admin-secret"

	served := []string{}
	used := map[string]bool{}
	for _, route := range server.routes() {
		if entry := leftOutBy(needsDashboard, route.pattern); entry != "" {
			used[entry] = true
			if !refusesAPIKey(server, route.pattern) {
				t.Errorf("%s works with an API key. Describe it in openapi.json and take it off needsDashboard.", route.pattern)
			}
			continue
		}
		if entry := leftOutBy(signsIn, route.pattern); entry != "" {
			used[entry] = true
			continue
		}
		pattern := route.pattern
		if pattern == "/api/mcp" {
			// It is registered for every method and does its work in POST.
			pattern = "POST " + pattern
		}
		served = append(served, pattern)
	}

	for _, pattern := range served {
		if !slices.Contains(documented, pattern) {
			t.Errorf("%s is missing from openapi.json. If an API key can't use it, add it to needsDashboard or signsIn.", pattern)
		}
	}
	for _, pattern := range documented {
		if !slices.Contains(served, pattern) {
			t.Errorf("openapi.json describes %s, which is not a documented route of the server", pattern)
			continue
		}
		if refusesAPIKey(server, pattern) {
			t.Errorf("openapi.json describes %s, which refuses an API key", pattern)
		}
	}
	for _, entry := range slices.Concat(needsDashboard, signsIn) {
		if !used[entry] {
			t.Errorf("%s is left out of openapi.json but matches no route. Remove the entry.", entry)
		}
	}
}

func documentedRoutes(t *testing.T) []string {
	t.Helper()
	contents, err := os.ReadFile(openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(contents, &file); err != nil {
		t.Fatal(err)
	}
	documented := []string{}
	for path, item := range file.Paths {
		for field := range item {
			if field != "parameters" {
				documented = append(documented, strings.ToUpper(field)+" "+path)
			}
		}
	}
	return documented
}

// leftOutBy returns the entry that covers pattern. An exact entry wins over one
// for a whole subtree.
func leftOutBy(entries []string, pattern string) string {
	if slices.Contains(entries, pattern) {
		return pattern
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry, "/") && strings.HasPrefix(pattern, entry) {
			return entry
		}
	}
	return ""
}

// refusesAPIKey calls a route with a key that has every scope, and reports
// whether the route turned the key itself down.
func refusesAPIKey(server *Server, pattern string) bool {
	method, path, named := strings.Cut(pattern, " ")
	methods := []string{method}
	if !named {
		path = pattern
		methods = []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete}
	}
	path = pathParameter.ReplaceAllString(path, "x")
	if strings.HasSuffix(path, "/") {
		path += "x"
	}
	refused := false
	for _, method := range methods {
		switch code := sendJSON(server, method, path, "{}").Code; {
		case code < 400:
			return false
		case code == http.StatusUnauthorized || code == http.StatusForbidden:
			refused = true
		}
	}
	return refused
}
