package api

// OAuth 2.1 sign-in for the MCP endpoint, following the MCP authorization
// spec (2025-06-18). Clients such as ChatGPT that cannot send a fixed token
// use it to obtain one:
//
//  1. A request to /api/mcp without a token gets 401 with a WWW-Authenticate
//     header pointing at the protected resource metadata (RFC 9728).
//  2. The client reads the authorization server metadata (RFC 8414) and
//     registers itself (RFC 7591) at /oauth/register.
//  3. The user approves the client on the /oauth/authorize page, choosing a
//     workspace and whether the client may submit proposals.
//  4. The client exchanges the code (with its PKCE verifier) at /oauth/token
//     and receives an ordinary Weave integration token, which appears on the
//     Integrations page and can be revoked there like any other credential.
//
// Tokens do not expire, so no refresh tokens are issued.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"weave/internal/jsval"
	"weave/internal/model"
	"weave/internal/store"
)

const (
	pendingAuthTTL = 10 * time.Minute // time to fill in the approval page
	authCodeTTL    = 5 * time.Minute  // time to exchange a code for a token
	maxPending     = 1000             // in-flight approvals and codes, each
	maxOAuthClient = 200              // registered clients kept; oldest dropped
	maxFormBytes   = 64 << 10
)

// pendingAuth is a validated authorization request waiting on the approval
// page. Its random ID is the only thing the page posts back, so another site
// cannot forge an approval (it cannot read the ID).
type pendingAuth struct {
	clientID      string
	clientName    string
	redirectURI   string
	state         string
	codeChallenge string
	expires       time.Time
}

// authCode is an approved request waiting to be exchanged for a token.
type authCode struct {
	clientID      string
	clientName    string
	redirectURI   string
	codeChallenge string
	workspaceID   string
	allowPropose  bool
	expires       time.Time
}

type oauthState struct {
	mu      sync.Mutex
	pending map[string]*pendingAuth
	codes   map[string]*authCode
}

func newOAuthState() *oauthState {
	return &oauthState{pending: map[string]*pendingAuth{}, codes: map[string]*authCode{}}
}

// prune drops expired entries. Callers hold o.mu.
func (o *oauthState) prune(now time.Time) {
	for k, p := range o.pending {
		if now.After(p.expires) {
			delete(o.pending, k)
		}
	}
	for k, c := range o.codes {
		if now.After(c.expires) {
			delete(o.codes, k)
		}
	}
}

func (s *Server) registerOAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", cors(s.protectedResourceMetadata))
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/{rest...}", cors(s.protectedResourceMetadata))
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", cors(s.authServerMetadata))
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/{rest...}", cors(s.authServerMetadata))
	mux.HandleFunc("POST /oauth/register", cors(s.oauthRegister))
	mux.HandleFunc("POST /oauth/token", cors(s.oauthToken))
	mux.HandleFunc("GET /oauth/authorize", s.oauthAuthorizePage)
	mux.HandleFunc("POST /oauth/authorize", s.oauthAuthorizeSubmit)
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-authorization-server",
		"/oauth/register", "/oauth/token"} {
		mux.HandleFunc("OPTIONS "+p, cors(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
	}
}

// cors lets browser-based MCP clients (such as MCP Inspector) read the
// metadata and call the registration and token endpoints. None of these rely
// on cookies, so allowing any origin exposes nothing.
func cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
		h(w, r)
	}
}

// baseURL is the public address of this server, without a trailing slash.
func (s *Server) baseURL(r *http.Request) string {
	if s.PublicURL != "" {
		return strings.TrimRight(s.PublicURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		scheme = strings.TrimSpace(strings.Split(p, ",")[0])
	}
	host := r.Host
	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		host = strings.TrimSpace(strings.Split(h, ",")[0])
	}
	return scheme + "://" + host
}

func (s *Server) resourceMetadataURL(r *http.Request) string {
	return s.baseURL(r) + "/.well-known/oauth-protected-resource"
}

func (s *Server) protectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.baseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 base + "/api/mcp",
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Weave",
	})
}

func (s *Server) authServerMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.baseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

// ---- Dynamic client registration (RFC 7591) ----

func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// validRedirectURI accepts https URLs, and http only on the local machine
// (for desktop clients that listen on a loopback port).
func validRedirectURI(raw string) bool {
	if len(raw) > 2000 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	arr, _ := jsval.Array(b["redirect_uris"])
	uris := jsval.Strings(arr)
	if len(uris) == 0 || len(uris) > 10 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must list 1 to 10 URLs")
		return
	}
	for _, u := range uris {
		if !validRedirectURI(u) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri",
				"Redirect URIs must use https, or http on localhost: "+u)
			return
		}
	}
	if m := jsval.String(b["token_endpoint_auth_method"]); b["token_endpoint_auth_method"] != nil && m != "none" {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata",
			"Only public clients are supported (token_endpoint_auth_method \"none\", with PKCE)")
		return
	}
	name := strings.TrimSpace(jsval.String(b["client_name"]))
	if b["client_name"] == nil || name == "" {
		name = "MCP client"
	}
	name = jsval.Truncate(name, 100)

	client := model.OAuthClient{
		ClientID:     store.GenerateID("oc") + randomHex(8),
		ClientName:   name,
		RedirectURIs: uris,
		CreatedAt:    store.Now(),
	}
	s.withDB(w, func(db *model.Database) reply {
		db.OAuthClients = model.Prepend(db.OAuthClients, client)
		if len(db.OAuthClients) > maxOAuthClient {
			db.OAuthClients = db.OAuthClients[:maxOAuthClient]
		}
		return saved(http.StatusCreated, map[string]any{
			"client_id":                  client.ClientID,
			"client_id_issued_at":        time.Now().Unix(),
			"client_name":                client.ClientName,
			"redirect_uris":              client.RedirectURIs,
			"grant_types":                []string{"authorization_code"},
			"response_types":             []string{"code"},
			"token_endpoint_auth_method": "none",
		})
	})
}

// ---- Authorization endpoint ----

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

func (s *Server) findClient(clientID string) (*model.OAuthClient, error) {
	s.store.Lock()
	defer s.store.Unlock()
	db, err := s.store.Read()
	if err != nil {
		return nil, err
	}
	c := find(db.OAuthClients, func(c *model.OAuthClient) bool { return c.ClientID == clientID })
	if c == nil {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}

// redirectWith sends the browser back to the client with query parameters.
func redirectWith(w http.ResponseWriter, r *http.Request, redirectURI string, params url.Values) {
	u, _ := url.Parse(redirectURI) // validated at registration
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func redirectError(w http.ResponseWriter, r *http.Request, redirectURI, state, code, description string) {
	p := url.Values{"error": {code}, "error_description": {description}}
	if state != "" {
		p.Set("state", state)
	}
	redirectWith(w, r, redirectURI, p)
}

// approvalNeedsLogin: the app has a login, no separate approval password is
// set, and the visitor is not signed in, so they must sign in first.
func (s *Server) approvalNeedsLogin(r *http.Request) bool {
	return s.AppPassword != "" && s.OAuthPassword == "" && !s.loggedIn(r)
}

// approvalNeedsPassword: the approval password must be typed, unless the
// visitor is already signed in to the app.
func (s *Server) approvalNeedsPassword(r *http.Request) bool {
	return s.OAuthPassword != "" && !(s.AppPassword != "" && s.loggedIn(r))
}

func (s *Server) oauthAuthorizePage(w http.ResponseWriter, r *http.Request) {
	if s.approvalNeedsLogin(r) {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	q := r.URL.Query()
	clientID := q.Get("client_id")
	client, err := s.findClient(clientID)
	if err != nil {
		internalError(w, err)
		return
	}
	// Without a known client and redirect URI there is nowhere safe to send
	// errors, so they are shown on the page instead.
	if client == nil {
		renderOAuthMessage(w, http.StatusBadRequest, "Unknown client",
			"This sign-in link names an AI client that is not registered with Weave. Start the connection again from your AI client.")
		return
	}
	redirectURI := q.Get("redirect_uri")
	if redirectURI == "" && len(client.RedirectURIs) == 1 {
		redirectURI = client.RedirectURIs[0]
	}
	if !slices.Contains(client.RedirectURIs, redirectURI) {
		renderOAuthMessage(w, http.StatusBadRequest, "Invalid redirect address",
			"The address this sign-in would return to was not registered by the client.")
		return
	}

	state := q.Get("state")
	if q.Get("response_type") != "code" {
		redirectError(w, r, redirectURI, state, "unsupported_response_type", "Only response_type=code is supported")
		return
	}
	challenge := q.Get("code_challenge")
	if challenge == "" || q.Get("code_challenge_method") != "S256" {
		redirectError(w, r, redirectURI, state, "invalid_request", "PKCE with code_challenge_method=S256 is required")
		return
	}

	id := randomHex(16)
	o := s.oauth
	o.mu.Lock()
	o.prune(time.Now())
	full := len(o.pending) >= maxPending
	if !full {
		o.pending[id] = &pendingAuth{
			clientID: client.ClientID, clientName: client.ClientName, redirectURI: redirectURI,
			state: state, codeChallenge: challenge, expires: time.Now().Add(pendingAuthTTL),
		}
	}
	o.mu.Unlock()
	if full {
		renderOAuthMessage(w, http.StatusServiceUnavailable, "Too many sign-ins in progress", "Try again in a few minutes.")
		return
	}
	s.renderConsent(w, r, http.StatusOK, id, client.ClientName, redirectURI, "")
}

func (s *Server) oauthAuthorizeSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		renderOAuthMessage(w, http.StatusBadRequest, "Invalid request", "The approval form could not be read.")
		return
	}
	id := r.PostForm.Get("request_id")

	o := s.oauth
	o.mu.Lock()
	o.prune(time.Now())
	p := o.pending[id]
	o.mu.Unlock()
	if p == nil {
		renderOAuthMessage(w, http.StatusBadRequest, "This sign-in has expired",
			"Start the connection again from your AI client.")
		return
	}

	if r.PostForm.Get("action") != "approve" {
		s.takePending(id)
		redirectError(w, r, p.redirectURI, p.state, "access_denied", "The Weave owner denied access")
		return
	}

	if s.approvalNeedsLogin(r) {
		renderOAuthMessage(w, http.StatusUnauthorized, "Sign in required",
			"Your Weave session has ended. Start the connection again from your AI client and sign in when asked.")
		return
	}
	if s.approvalNeedsPassword(r) &&
		subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(s.OAuthPassword)) != 1 {
		s.renderConsent(w, r, http.StatusUnauthorized, id, p.clientName, p.redirectURI, "Wrong approval password.")
		return
	}

	workspaceID := r.PostForm.Get("workspace_id")
	var wsOK bool
	ok := s.withDB(w, func(db *model.Database) reply {
		wsOK = find(db.Workspaces, func(ws *model.Workspace) bool { return ws.ID == workspaceID }) != nil
		return reply{}
	})
	if !ok {
		return
	}
	if !wsOK {
		s.renderConsent(w, r, http.StatusBadRequest, id, p.clientName, p.redirectURI, "Choose a workspace.")
		return
	}
	if s.takePending(id) == nil {
		renderOAuthMessage(w, http.StatusBadRequest, "This sign-in has expired",
			"Start the connection again from your AI client.")
		return
	}

	code := randomHex(24)
	o.mu.Lock()
	o.prune(time.Now())
	full := len(o.codes) >= maxPending
	if !full {
		o.codes[code] = &authCode{
			clientID: p.clientID, clientName: p.clientName, redirectURI: p.redirectURI,
			codeChallenge: p.codeChallenge, workspaceID: workspaceID,
			allowPropose: r.PostForm.Get("allow_propose") == "on",
			expires:      time.Now().Add(authCodeTTL),
		}
	}
	o.mu.Unlock()
	if full {
		redirectError(w, r, p.redirectURI, p.state, "temporarily_unavailable", "Too many sign-ins in progress")
		return
	}
	params := url.Values{"code": {code}}
	if p.state != "" {
		params.Set("state", p.state)
	}
	redirectWith(w, r, p.redirectURI, params)
}

// takePending removes and returns a pending request, or nil if it is gone.
func (s *Server) takePending(id string) *pendingAuth {
	s.oauth.mu.Lock()
	defer s.oauth.mu.Unlock()
	p := s.oauth.pending[id]
	delete(s.oauth.pending, id)
	return p
}

// ---- Token endpoint ----

func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(want), []byte(challenge)) == 1
}

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "Send the token request as form data")
		return
	}
	f := r.PostForm
	if f.Get("grant_type") != "authorization_code" {
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "Only authorization_code is supported")
		return
	}
	clientID := f.Get("client_id")
	if clientID == "" {
		clientID, _, _ = r.BasicAuth()
	}

	o := s.oauth
	o.mu.Lock()
	o.prune(time.Now())
	c := o.codes[f.Get("code")]
	delete(o.codes, f.Get("code")) // single use, even when the request fails
	o.mu.Unlock()

	switch {
	case c == nil:
		oauthError(w, http.StatusBadRequest, "invalid_grant", "The authorization code is invalid, used or expired")
		return
	case c.clientID != clientID:
		oauthError(w, http.StatusBadRequest, "invalid_grant", "The code was issued to a different client")
		return
	case f.Get("redirect_uri") != "" && f.Get("redirect_uri") != c.redirectURI:
		oauthError(w, http.StatusBadRequest, "invalid_grant", "redirect_uri does not match the authorization request")
		return
	case !pkceMatches(f.Get("code_verifier"), c.codeChallenge):
		oauthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	s.withDB(w, func(db *model.Database) reply {
		ws := find(db.Workspaces, func(ws *model.Workspace) bool { return ws.ID == c.workspaceID })
		if ws == nil {
			return reply{status: http.StatusBadRequest,
				body: map[string]string{"error": "invalid_grant", "error_description": "The workspace no longer exists"}}
		}
		access, permissions := "read", []string{"read_context"}
		if c.allowPropose {
			access, permissions = "read_propose", []string{"read_context", "propose_knowledge", "read_sources"}
		}
		scopes := []model.ProjectPermissionScope{}
		for _, p := range db.Projects {
			if p.WorkspaceID == ws.ID && p.Status == "active" {
				scopes = append(scopes, model.ProjectPermissionScope{ProjectID: p.ID, Access: access})
			}
		}

		token, prefix := store.GenerateAPIToken()
		now := store.Now()
		in := model.Integration{
			ID:                 store.GenerateID("int"),
			WorkspaceID:        ws.ID,
			Name:               c.clientName,
			ClientLabel:        c.clientName + " (OAuth)",
			IntegrationType:    "mcp",
			ConnectionStatus:   "disconnected",
			ProjectPermissions: scopes,
			Permissions:        permissions,
			TokenPrefix:        prefix,
			TokenValue:         token,
			CreatedAt:          now,
		}
		db.Integrations = model.Prepend(db.Integrations, in)
		db.Activities = model.Prepend(db.Activities, newActivity(ws.ID, "", "", "integration_created", ownerName,
			fmt.Sprintf(`Approved OAuth access for "%s" (%d projects)`, c.clientName, len(scopes)), now))
		log.Printf("oauth: issued token for client %q in workspace %s", c.clientName, ws.ID)
		return saved(http.StatusOK, map[string]any{
			"access_token": token,
			"token_type":   "Bearer",
		})
	})
}

// ---- Pages ----

var consentPage = template.Must(template.New("consent").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Connect {{.Client}} to Weave</title>
<style>
body{font-family:system-ui,sans-serif;background:#f6f7f9;color:#1d2230;margin:0;display:flex;justify-content:center;padding:48px 16px}
main{background:#fff;border:1px solid #e3e6eb;border-radius:12px;max-width:440px;width:100%;padding:28px}
h1{font-size:20px;margin:0 0 8px}p{line-height:1.5;margin:0 0 16px;color:#454c5c}
label{display:block;font-weight:600;margin:16px 0 6px}select,input[type=password]{width:100%;padding:8px;border:1px solid #c9ced6;border-radius:8px;font-size:15px;box-sizing:border-box}
.check{display:flex;gap:8px;align-items:flex-start;font-weight:400;margin-top:16px}.check input{margin-top:4px}
.error{background:#fdecec;color:#9b1c1c;padding:10px 12px;border-radius:8px}
.small{font-size:13px;color:#6b7280;word-break:break-all}
.actions{display:flex;gap:12px;margin-top:24px}button{flex:1;padding:10px;border-radius:8px;font-size:15px;cursor:pointer;border:1px solid #c9ced6;background:#fff}
button[value=approve]{background:#1d2230;color:#fff;border-color:#1d2230}
</style></head><body><main>
<h1>Connect {{.Client}} to Weave?</h1>
<p><strong>{{.Client}}</strong> wants to read the confirmed knowledge in one of your Weave workspaces.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/oauth/authorize">
<input type="hidden" name="request_id" value="{{.RequestID}}">
<label for="workspace">Workspace</label>
<select id="workspace" name="workspace_id">{{range .Workspaces}}<option value="{{.ID}}">{{.Name}}</option>{{end}}</select>
<label class="check"><input type="checkbox" name="allow_propose" checked> Allow submitting proposals to the Review Queue. Nothing is added to the knowledge base until you approve it.</label>
{{if .NeedPassword}}<label for="password">Approval password</label><input id="password" type="password" name="password" autocomplete="current-password" required>{{end}}
<div class="actions"><button type="submit" name="action" value="deny">Deny</button><button type="submit" name="action" value="approve">Allow access</button></div>
</form>
<p class="small" style="margin-top:20px">Access covers all active projects in the workspace. You can revoke it any time on the Integrations page.<br>Returns to: {{.Redirect}}</p>
</main></body></html>`))

var messagePage = template.Must(template.New("message").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>body{font-family:system-ui,sans-serif;background:#f6f7f9;color:#1d2230;display:flex;justify-content:center;padding:48px 16px}
main{background:#fff;border:1px solid #e3e6eb;border-radius:12px;max-width:440px;padding:28px}h1{font-size:20px;margin:0 0 8px}p{line-height:1.5;color:#454c5c}</style>
</head><body><main><h1>{{.Title}}</h1><p>{{.Message}}</p></main></body></html>`))

func setPageHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// The approval page must not be framed by another site (clickjacking).
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; default-src 'none'; style-src 'unsafe-inline'; form-action 'self' https: http://localhost:* http://127.0.0.1:*")
}

func renderOAuthMessage(w http.ResponseWriter, status int, title, message string) {
	setPageHeaders(w)
	w.WriteHeader(status)
	_ = messagePage.Execute(w, map[string]string{"Title": title, "Message": message})
}

func (s *Server) renderConsent(w http.ResponseWriter, r *http.Request, status int, requestID, client, redirect, errMsg string) {
	s.store.Lock()
	db, err := s.store.Read()
	s.store.Unlock()
	if err != nil {
		internalError(w, err)
		return
	}
	setPageHeaders(w)
	w.WriteHeader(status)
	_ = consentPage.Execute(w, map[string]any{
		"Client": client, "RequestID": requestID, "Redirect": redirect, "Error": errMsg,
		"Workspaces": db.Workspaces, "NeedPassword": s.approvalNeedsPassword(r),
	})
}
