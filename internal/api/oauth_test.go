package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"weave/internal/store"
)

const testRedirect = "https://chatgpt.com/connector_platform_oauth_redirect"

// oauthHarness is a harness whose server can be configured before use.
func oauthHarness(t *testing.T, configure func(*Server)) *harness {
	t.Helper()
	dir := tempDir(t)
	st := store.New(filepath.Join(dir, "data"))
	ext := &stubExtractor{}
	srv := New(st, ext, filepath.Join(dir, "dist"))
	if configure != nil {
		configure(srv)
	}
	return &harness{t: t, h: srv.Handler(), store: st, ext: ext}
}

// raw sends a request and returns the recorder, for non-JSON responses.
func (h *harness) raw(method, target, contentType, body string, headers ...string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func (h *harness) form(target string, values url.Values) *httptest.ResponseRecorder {
	return h.raw(http.MethodPost, target, "application/x-www-form-urlencoded", values.Encode())
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON %q: %v", rec.Body.String(), err)
	}
	return out
}

func registerClient(t *testing.T, h *harness) string {
	t.Helper()
	status, body := h.do(http.MethodPost, "/oauth/register", map[string]any{
		"client_name": "ChatGPT", "redirect_uris": []string{testRedirect},
		"token_endpoint_auth_method": "none",
	})
	expectStatus(t, status, http.StatusCreated, body)
	id, _ := body["client_id"].(string)
	if id == "" {
		t.Fatalf("no client_id in %v", body)
	}
	return id
}

const testVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk-weave-test"

func challengeFor(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

var requestIDPattern = regexp.MustCompile(`name="request_id" value="([0-9a-f]+)"`)

// openConsent loads the approval page and returns its request ID.
func openConsent(t *testing.T, h *harness, clientID string) string {
	t.Helper()
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {testRedirect},
		"code_challenge": {challengeFor(testVerifier)}, "code_challenge_method": {"S256"},
		"state": {"xyz"}, "resource": {"http://example.com/api/mcp"},
	}
	rec := h.raw(http.MethodGet, "/oauth/authorize?"+q.Encode(), "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize page: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("approval page can be framed")
	}
	m := requestIDPattern.FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatalf("no request_id in page: %s", rec.Body.String())
	}
	return m[1]
}

func approve(t *testing.T, h *harness, requestID string, extra url.Values) *httptest.ResponseRecorder {
	t.Helper()
	v := url.Values{"request_id": {requestID}, "action": {"approve"}, "workspace_id": {"ws_northstar"},
		"allow_propose": {"on"}}
	for k, vs := range extra {
		v[k] = vs
	}
	return h.form("/oauth/authorize", v)
}

func codeFrom(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("approve: status %d, want 302 (%s)", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(loc.String(), testRedirect+"?") {
		t.Fatalf("redirected to %s", loc)
	}
	if loc.Query().Get("state") != "xyz" {
		t.Errorf("state = %q, want xyz", loc.Query().Get("state"))
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in %s", loc)
	}
	return code
}

func exchange(h *harness, clientID, code, verifier string) *httptest.ResponseRecorder {
	return h.form("/oauth/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {testRedirect}, "code_verifier": {verifier},
	})
}

func TestOAuthDiscovery(t *testing.T) {
	h := newHarness(t)

	rec := h.raw(http.MethodPost, "/api/mcp", "application/json", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("MCP without token: %d", rec.Code)
	}
	want := `Bearer resource_metadata="http://example.com/.well-known/oauth-protected-resource"`
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate = %q, want %q", got, want)
	}

	// Behind a proxy that terminates TLS (Cloudflare Tunnel).
	rec = h.raw(http.MethodGet, "/.well-known/oauth-protected-resource/api/mcp", "", "",
		"X-Forwarded-Proto", "https", "Host", "weave.example.com")
	prm := decode(t, rec)
	if prm["resource"] != "https://example.com/api/mcp" && prm["resource"] != "https://weave.example.com/api/mcp" {
		t.Errorf("resource = %v", prm["resource"])
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Error("metadata is missing CORS header")
	}

	_, as := h.do(http.MethodGet, "/.well-known/oauth-authorization-server", nil)
	for key, val := range map[string]string{
		"issuer":                 "http://example.com",
		"authorization_endpoint": "http://example.com/oauth/authorize",
		"token_endpoint":         "http://example.com/oauth/token",
		"registration_endpoint":  "http://example.com/oauth/register",
	} {
		if as[key] != val {
			t.Errorf("%s = %v, want %s", key, as[key], val)
		}
	}
	if methods, _ := as["code_challenge_methods_supported"].([]any); len(methods) != 1 || methods[0] != "S256" {
		t.Errorf("code_challenge_methods_supported = %v", as["code_challenge_methods_supported"])
	}

	// An explicit public URL wins over request headers.
	h2 := oauthHarness(t, func(s *Server) { s.PublicURL = "https://weave.rech-it.example/" })
	_, as = h2.do(http.MethodGet, "/.well-known/oauth-authorization-server", nil, "X-Forwarded-Host", "evil.example")
	if as["issuer"] != "https://weave.rech-it.example" {
		t.Errorf("issuer with PublicURL = %v", as["issuer"])
	}
}

func TestOAuthRegistrationValidation(t *testing.T) {
	h := newHarness(t)
	for _, uris := range [][]string{
		{}, {"http://evil.example/cb"}, {"javascript:alert(1)"}, {"https://ok.example/cb#frag"}, {"/relative"},
	} {
		status, body := h.do(http.MethodPost, "/oauth/register", map[string]any{"redirect_uris": uris})
		if status != http.StatusBadRequest || body["error"] != "invalid_redirect_uri" {
			t.Errorf("redirect_uris %v: %d %v", uris, status, body)
		}
	}
	status, body := h.do(http.MethodPost, "/oauth/register", map[string]any{
		"redirect_uris": []string{testRedirect}, "token_endpoint_auth_method": "client_secret_basic"})
	if status != http.StatusBadRequest {
		t.Errorf("confidential client: %d %v", status, body)
	}
	status, body = h.do(http.MethodPost, "/oauth/register", map[string]any{
		"redirect_uris": []string{"http://127.0.0.1:33418/callback"}})
	expectStatus(t, status, http.StatusCreated, body)
	if body["client_name"] != "MCP client" {
		t.Errorf("default client_name = %v", body["client_name"])
	}
}

func TestOAuthFullFlow(t *testing.T) {
	h := newHarness(t)
	clientID := registerClient(t, h)
	code := codeFrom(t, approve(t, h, openConsent(t, h, clientID), nil))

	rec := exchange(h, clientID, code, testVerifier)
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("token response may be cached")
	}
	tok := decode(t, rec)
	access, _ := tok["access_token"].(string)
	if !strings.HasPrefix(access, "wv_live_") || tok["token_type"] != "Bearer" {
		t.Fatalf("token response %v", tok)
	}

	// The token is an ordinary integration covering the workspace's active projects.
	db := h.db()
	in := db.Integrations[0]
	if in.TokenValue != access || in.Name != "ChatGPT" || in.WorkspaceID != "ws_northstar" {
		t.Fatalf("integration %+v", in)
	}
	active := 0
	for _, p := range db.Projects {
		if p.WorkspaceID == "ws_northstar" && p.Status == "active" {
			active++
		}
	}
	if len(in.ProjectPermissions) != active || active == 0 {
		t.Errorf("%d project permissions, want %d", len(in.ProjectPermissions), active)
	}
	for _, pp := range in.ProjectPermissions {
		if pp.Access != "read_propose" {
			t.Errorf("access %q, want read_propose", pp.Access)
		}
	}
	if !slices.Contains(in.Permissions, "propose_knowledge") {
		t.Errorf("permissions %v", in.Permissions)
	}

	// It works on the MCP endpoint.
	status, body := mcpCall(h, access, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	expectStatus(t, status, http.StatusOK, body)

	// Codes are single use.
	if rec := exchange(h, clientID, code, testVerifier); rec.Code != http.StatusBadRequest ||
		decode(t, rec)["error"] != "invalid_grant" {
		t.Errorf("reused code: %d %s", rec.Code, rec.Body.String())
	}

	// Revoking it on the Integrations page cuts off access.
	status, body = h.do(http.MethodPost, "/api/integrations/"+in.ID+"/revoke", nil)
	expectStatus(t, status, http.StatusOK, body)
	status, _ = mcpCall(h, access, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if status != http.StatusForbidden {
		t.Errorf("revoked token: %d", status)
	}
}

func TestOAuthReadOnlyApproval(t *testing.T) {
	h := newHarness(t)
	clientID := registerClient(t, h)
	id := openConsent(t, h, clientID)
	rec := h.form("/oauth/authorize", url.Values{"request_id": {id}, "action": {"approve"},
		"workspace_id": {"ws_northstar"}})
	rec = exchange(h, clientID, codeFrom(t, rec), testVerifier)
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body.String())
	}
	in := h.db().Integrations[0]
	if slices.Contains(in.Permissions, "propose_knowledge") || in.ProjectPermissions[0].Access != "read" {
		t.Errorf("read-only approval gave %v %v", in.Permissions, in.ProjectPermissions)
	}
}

func TestOAuthTokenChecks(t *testing.T) {
	h := newHarness(t)
	clientID := registerClient(t, h)
	other := registerClient(t, h)

	cases := []struct {
		name                string
		client, verifier    string
		grantType, redirect string
		wantErr             string
	}{
		{"wrong verifier", clientID, testVerifier + "x", "authorization_code", testRedirect, "invalid_grant"},
		{"short verifier", clientID, "short", "authorization_code", testRedirect, "invalid_grant"},
		{"other client", other, testVerifier, "authorization_code", testRedirect, "invalid_grant"},
		{"wrong redirect", clientID, testVerifier, "authorization_code", "https://other.example/cb", "invalid_grant"},
		{"refresh grant", clientID, testVerifier, "refresh_token", testRedirect, "unsupported_grant_type"},
	}
	for _, c := range cases {
		code := codeFrom(t, approve(t, h, openConsent(t, h, clientID), nil))
		rec := h.form("/oauth/token", url.Values{
			"grant_type": {c.grantType}, "code": {code}, "client_id": {c.client},
			"redirect_uri": {c.redirect}, "code_verifier": {c.verifier},
		})
		if rec.Code != http.StatusBadRequest || decode(t, rec)["error"] != c.wantErr {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if n := len(h.db().Integrations); n != 4 {
		t.Errorf("failed exchanges created integrations: %d, want the 4 seeded", n)
	}
}

func TestOAuthDenyAndBadRequests(t *testing.T) {
	h := newHarness(t)
	clientID := registerClient(t, h)

	rec := h.form("/oauth/authorize", url.Values{"request_id": {openConsent(t, h, clientID)}, "action": {"deny"}})
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || loc.Query().Get("error") != "access_denied" || loc.Query().Get("state") != "xyz" {
		t.Errorf("deny: %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// Unknown client or unregistered redirect: shown on the page, never redirected.
	for _, q := range []url.Values{
		{"client_id": {"oc_nope"}, "redirect_uri": {testRedirect}},
		{"client_id": {clientID}, "redirect_uri": {"https://evil.example/cb"}},
	} {
		q.Set("response_type", "code")
		q.Set("code_challenge", "abc")
		q.Set("code_challenge_method", "S256")
		rec := h.raw(http.MethodGet, "/oauth/authorize?"+q.Encode(), "", "")
		if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
			t.Errorf("%v: %d location %q", q, rec.Code, rec.Header().Get("Location"))
		}
	}

	// Missing PKCE: error sent back to the client.
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {testRedirect}, "state": {"s1"}}
	rec = h.raw(http.MethodGet, "/oauth/authorize?"+q.Encode(), "", "")
	loc, _ = url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || loc.Query().Get("error") != "invalid_request" {
		t.Errorf("no PKCE: %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// Forged or expired request IDs are refused.
	rec = h.form("/oauth/authorize", url.Values{"request_id": {"forged"}, "action": {"approve"},
		"workspace_id": {"ws_northstar"}})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("forged request_id: %d", rec.Code)
	}

	// Unknown workspace keeps the page open with an error.
	id := openConsent(t, h, clientID)
	rec = approve(t, h, id, url.Values{"workspace_id": {"ws_missing"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Choose a workspace") {
		t.Errorf("unknown workspace: %d", rec.Code)
	}
	codeFrom(t, approve(t, h, id, nil)) // the same request can still be approved
}

func TestOAuthApprovalPassword(t *testing.T) {
	h := oauthHarness(t, func(s *Server) { s.OAuthPassword = "correct horse" })
	clientID := registerClient(t, h)
	id := openConsent(t, h, clientID)

	rec := approve(t, h, id, url.Values{"password": {"wrong"}})
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Wrong approval password") {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	rec = approve(t, h, id, url.Values{"password": {"correct horse"}})
	if rec := exchange(h, clientID, codeFrom(t, rec), testVerifier); rec.Code != http.StatusOK {
		t.Fatalf("token after password: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOAuthKeepsDatabaseShape(t *testing.T) {
	h := newHarness(t)
	_, state := h.do(http.MethodGet, "/api/state", nil)
	if _, has := state["oauthClients"]; has {
		t.Error("oauthClients present before any client registered")
	}
	registerClient(t, h)
	if n := len(h.db().OAuthClients); n != 1 {
		t.Errorf("%d clients stored", n)
	}
}
