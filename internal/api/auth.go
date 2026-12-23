package api

// Password login for the web app. When Server.AppPassword is set, the app and
// its /api routes require a session cookie, obtained on /login. The endpoints
// AI clients use stay outside the login: they have their own tokens (MCP,
// REST, OAuth). Without a password the app stays open, as before.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie   = "weave_session"
	sessionLifetime = 30 * 24 * time.Hour
	loginMaxFails   = 5               // failed attempts per address ...
	loginLockout    = 5 * time.Minute // ... before it must wait this long
)

// isPublicPath lists the paths that never need the app login.
func isPublicPath(p string) bool {
	switch p {
	case "/api/mcp", "/oauth/register", "/oauth/token", "/oauth/authorize", "/login", "/logout", "/api/session":
		return true
	}
	return strings.HasPrefix(p, "/api/v1/") || strings.HasPrefix(p, "/.well-known/oauth-")
}

// sessionKey signs session cookies. It is derived from the password, so
// changing the password signs everyone out.
func (s *Server) sessionKey() []byte {
	m := hmac.New(sha256.New, []byte("weave-session-v1"))
	m.Write([]byte(s.AppPassword))
	return m.Sum(nil)
}

func (s *Server) signSession(expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	m := hmac.New(sha256.New, s.sessionKey())
	m.Write([]byte(exp))
	return exp + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// loggedIn reports whether the request carries a valid, unexpired session.
func (s *Server) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	exp, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	unix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > unix {
		return false
	}
	m := hmac.New(sha256.New, s.sessionKey())
	m.Write([]byte(exp))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sig), []byte(want)) == 1
}

// isHTTPS tells whether the browser reached Weave over HTTPS, directly or
// through a proxy such as Cloudflare Tunnel.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https")
}

// requireLogin wraps the app: requests outside isPublicPath need a session.
// API calls get 401 JSON (the frontend then goes to /login); pages redirect.
func (s *Server) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AppPassword == "" || isPublicPath(r.URL.Path) || s.loggedIn(r) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Login required", "loginRequired": true})
			return
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
	})
}

// safeNext keeps the post-login redirect on this site: a path, not "//host".
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

// ---- Rate limiting of failed logins ----

type loginLimiter struct {
	mu    sync.Mutex
	fails map[string]*loginFails
}

type loginFails struct {
	count       int
	lockedUntil time.Time
}

func newLoginLimiter() *loginLimiter { return &loginLimiter{fails: map[string]*loginFails{}} }

// clientAddress is the visitor's IP. Behind Cloudflare every request comes
// from the local tunnel, so Cloudflare's header is used when present.
func clientAddress(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (l *loginLimiter) locked(addr string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.fails[addr]
	return f != nil && now.Before(f.lockedUntil)
}

func (l *loginLimiter) fail(addr string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.fails) > 10000 { // forget old entries rather than grow without bound
		for k, f := range l.fails {
			if now.After(f.lockedUntil) {
				delete(l.fails, k)
			}
		}
	}
	f := l.fails[addr]
	if f == nil {
		f = &loginFails{}
		l.fails[addr] = f
	}
	f.count++
	if f.count >= loginMaxFails {
		f.lockedUntil = now.Add(loginLockout)
		f.count = 0
	}
}

func (l *loginLimiter) succeed(addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, addr)
}

// ---- Handlers ----

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.AppPassword == "" || s.loggedIn(r) {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusFound)
		return
	}
	renderLogin(w, http.StatusOK, safeNext(r.URL.Query().Get("next")), "")
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		renderLogin(w, http.StatusBadRequest, "/", "The form could not be read.")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	if s.AppPassword == "" {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	addr, now := clientAddress(r), time.Now()
	if s.logins.locked(addr, now) {
		renderLogin(w, http.StatusTooManyRequests, next, "Too many wrong passwords. Wait 5 minutes and try again.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(s.AppPassword)) != 1 {
		s.logins.fail(addr, now)
		renderLogin(w, http.StatusUnauthorized, next, "Wrong password.")
		return
	}
	s.logins.succeed(addr)
	expires := now.Add(sessionLifetime)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: s.signSession(expires), Path: "/", Expires: expires,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// sessionInfo tells the frontend whether a login is in use (to show Log out).
func (s *Server) sessionInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"passwordEnabled": s.AppPassword != "",
		"loggedIn":        s.AppPassword != "" && s.loggedIn(r),
	})
}

var loginTemplate = template.Must(template.New("login").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in to Weave</title>
<style>
body{font-family:system-ui,sans-serif;background:#0d0f14;color:#e6e8ee;margin:0;display:flex;justify-content:center;padding:96px 16px}
main{background:#12141a;border:1px solid #232631;border-radius:12px;max-width:360px;width:100%;padding:28px}
h1{font-size:20px;margin:0 0 6px}p{margin:0 0 18px;color:#9aa1b2;font-size:14px}
label{display:block;font-weight:600;font-size:14px;margin-bottom:6px}
input{width:100%;padding:10px;border:1px solid #2c303c;border-radius:8px;background:#181b22;color:#e6e8ee;font-size:15px;box-sizing:border-box}
button{width:100%;margin-top:16px;padding:10px;border:0;border-radius:8px;background:#e6e8ee;color:#12141a;font-size:15px;font-weight:600;cursor:pointer}
.error{background:#3a1717;color:#f3b4b4;padding:10px 12px;border-radius:8px;font-size:14px}
</style></head><body><main>
<h1>Weave</h1><p>Enter the password to open your workspace.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/login">
<input type="hidden" name="next" value="{{.Next}}">
<label for="password">Password</label>
<input id="password" type="password" name="password" autocomplete="current-password" autofocus required>
<button type="submit">Sign in</button>
</form></main></body></html>`))

func renderLogin(w http.ResponseWriter, status int, next, errMsg string) {
	setPageHeaders(w)
	w.WriteHeader(status)
	_ = loginTemplate.Execute(w, map[string]string{"Next": next, "Error": errMsg})
}
