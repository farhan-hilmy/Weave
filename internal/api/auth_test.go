package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testAppPassword = "open sesame 42"

func loginHarness(t *testing.T, configure func(*Server)) *harness {
	t.Helper()
	return oauthHarness(t, func(s *Server) {
		s.AppPassword = testAppPassword
		if configure != nil {
			configure(s)
		}
	})
}

// login signs in and returns the session cookie as a Cookie header value.
func login(t *testing.T, h *harness) string {
	t.Helper()
	rec := h.form("/login", url.Values{"password": {testAppPassword}, "next": {"/"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatal("no session cookie set")
	return ""
}

func TestAppOpenWithoutPassword(t *testing.T) {
	h := newHarness(t)
	if status, _ := h.do(http.MethodGet, "/api/state", nil); status != http.StatusOK {
		t.Errorf("/api/state without password configured: %d", status)
	}
	_, info := h.do(http.MethodGet, "/api/session", nil)
	if info["passwordEnabled"] != false {
		t.Errorf("session info %v", info)
	}
}

func TestLoginProtectsAppAndAPI(t *testing.T) {
	h := loginHarness(t, nil)

	status, body := h.do(http.MethodGet, "/api/state", nil)
	if status != http.StatusUnauthorized || body["loginRequired"] != true {
		t.Fatalf("/api/state without session: %d %v", status, body)
	}
	if status, _ := h.do(http.MethodPost, "/api/demo/reset", nil); status != http.StatusUnauthorized {
		t.Errorf("/api/demo/reset without session: %d", status)
	}
	rec := h.raw(http.MethodGet, "/projects/x?tab=1", "", "")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login?next="+url.QueryEscape("/projects/x?tab=1") {
		t.Errorf("page without session: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := h.raw(http.MethodGet, "/login", "", ""); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `name="password"`) {
		t.Errorf("login page: %d", rec.Code)
	}

	// Wrong password, then the right one.
	if rec := h.form("/login", url.Values{"password": {"nope"}}); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong password: %d", rec.Code)
	}
	rec = h.form("/login", url.Values{"password": {testAppPassword}, "next": {"/projects/x"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/projects/x" {
		t.Fatalf("login: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	c := rec.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure {
		t.Errorf("cookie flags: HttpOnly=%v SameSite=%v Secure=%v (plain http)", c.HttpOnly, c.SameSite, c.Secure)
	}
	cookie := c.Name + "=" + c.Value

	if status, _ := h.do(http.MethodGet, "/api/state", nil, "Cookie", cookie); status != http.StatusOK {
		t.Errorf("/api/state with session: %d", status)
	}
	_, info := h.do(http.MethodGet, "/api/session", nil, "Cookie", cookie)
	if info["passwordEnabled"] != true || info["loggedIn"] != true {
		t.Errorf("session info %v", info)
	}

	// Tampered and expired cookies are refused.
	for _, bad := range []string{
		cookie + "x",
		sessionCookie + "=9999999999.AAAA",
		sessionCookie + "=" + (&Server{AppPassword: testAppPassword}).signSession(time.Now().Add(-time.Minute)),
		sessionCookie + "=" + (&Server{AppPassword: "other password"}).signSession(time.Now().Add(time.Hour)),
	} {
		if status, _ := h.do(http.MethodGet, "/api/state", nil, "Cookie", bad); status != http.StatusUnauthorized {
			t.Errorf("cookie %q: %d", bad, status)
		}
	}

	// Logging out clears the cookie.
	rec = h.raw(http.MethodPost, "/logout", "", "", "Cookie", cookie)
	if rec.Code != http.StatusSeeOther || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Errorf("logout: %d %v", rec.Code, rec.Result().Cookies())
	}
}

func TestLoginLeavesAIEndpointsOpen(t *testing.T) {
	h := loginHarness(t, nil)

	// Token-protected endpoints keep their own checks, without a session.
	status, body := mcpCall(h, h.token("int_mcp_primary"), map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	expectStatus(t, status, http.StatusOK, body)
	status, body = h.do(http.MethodGet, "/api/v1/projects/proj_atlas_auth/context", nil,
		"Authorization", "Bearer "+h.token("int_mcp_primary"))
	expectStatus(t, status, http.StatusOK, body)
	if status, _ := h.do(http.MethodGet, "/.well-known/oauth-authorization-server", nil); status != http.StatusOK {
		t.Errorf("OAuth metadata: %d", status)
	}
	registerClient(t, h)
}

func TestLoginRedirectStaysOnSite(t *testing.T) {
	h := loginHarness(t, nil)
	for _, next := range []string{"//evil.example/x", "https://evil.example", "/\\evil.example", "javascript:alert(1)"} {
		rec := h.form("/login", url.Values{"password": {testAppPassword}, "next": {next}})
		if loc := rec.Header().Get("Location"); loc != "/" {
			t.Errorf("next %q redirected to %q", next, loc)
		}
	}
}

func TestLoginLockout(t *testing.T) {
	h := loginHarness(t, nil)
	attempt := func(ip, password string) int {
		req := url.Values{"password": {password}}
		return h.raw(http.MethodPost, "/login", "application/x-www-form-urlencoded", req.Encode(),
			"CF-Connecting-IP", ip).Code
	}
	for range loginMaxFails {
		attempt("203.0.113.9", "wrong")
	}
	if code := attempt("203.0.113.9", testAppPassword); code != http.StatusTooManyRequests {
		t.Errorf("after %d failures: %d, want 429", loginMaxFails, code)
	}
	if code := attempt("198.51.100.7", testAppPassword); code != http.StatusSeeOther {
		t.Errorf("another address: %d, want 303", code)
	}
}

func TestLoginSecureCookieBehindTunnel(t *testing.T) {
	h := loginHarness(t, nil)
	rec := h.raw(http.MethodPost, "/login", "application/x-www-form-urlencoded",
		url.Values{"password": {testAppPassword}}.Encode(), "X-Forwarded-Proto", "https")
	if c := rec.Result().Cookies(); len(c) == 0 || !c[0].Secure {
		t.Errorf("cookie over https is not Secure: %v", c)
	}
}

func TestApprovalPageUsesAppLogin(t *testing.T) {
	// App login only: the approval page asks you to sign in, then needs no
	// extra password.
	h := loginHarness(t, nil)
	clientID := registerClient(t, h)
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {testRedirect},
		"code_challenge": {challengeFor(testVerifier)}, "code_challenge_method": {"S256"}, "state": {"xyz"},
	}
	target := "/oauth/authorize?" + q.Encode()
	rec := h.raw(http.MethodGet, target, "", "")
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/login?next=") {
		t.Fatalf("approval page without session: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := login(t, h)
	rec = h.raw(http.MethodGet, target, "", "", "Cookie", cookie)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("approval page with session: %d, password field shown: %v", rec.Code,
			strings.Contains(rec.Body.String(), `name="password"`))
	}
	id := requestIDPattern.FindStringSubmatch(rec.Body.String())[1]
	form := url.Values{"request_id": {id}, "action": {"approve"}, "workspace_id": {"ws_northstar"}}
	if rec := h.raw(http.MethodPost, "/oauth/authorize", "application/x-www-form-urlencoded", form.Encode()); rec.Code != http.StatusUnauthorized {
		t.Errorf("approval without session: %d, want 401", rec.Code)
	}
	rec = h.raw(http.MethodPost, "/oauth/authorize", "application/x-www-form-urlencoded", form.Encode(), "Cookie", cookie)
	if rec := exchange(h, clientID, codeFrom(t, rec), testVerifier); rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body.String())
	}

	// Both set: signed in skips the approval password; signed out must type it.
	h2 := loginHarness(t, func(s *Server) { s.OAuthPassword = "approve me" })
	clientID = registerClient(t, h2)
	q.Set("client_id", clientID)
	target = "/oauth/authorize?" + q.Encode()
	if rec := h2.raw(http.MethodGet, target, "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Errorf("signed out with approval password: %d, want page with password field", rec.Code)
	}
	if rec := h2.raw(http.MethodGet, target, "", "", "Cookie", login(t, h2)); strings.Contains(rec.Body.String(), `name="password"`) {
		t.Error("signed in, but the approval password is still asked")
	}
}
