// Package api implements Weave's HTTP API (/api/...), the MCP endpoint and
// the static SPA fallback. It is a port of the former Express server
// (server.ts, server/routes.ts, server/mcpHandler.ts).
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"weave/internal/ai"
	"weave/internal/model"
	"weave/internal/store"
)

const (
	maxBodyBytes = 5 << 20 // express.json({ limit: '5mb' })

	ownerName     = "Farhan Hilmy"
	ownerEmail    = "farhanmuftihilmy@gmail.com"
	extractorName = "Weave Extractor"
)

type Server struct {
	store     *store.Store
	extractor ai.Extractor
	distDir   string
	oauth     *oauthState
	logins    *loginLimiter

	// AppPassword, when set, protects the web app and its /api routes with
	// a login page. AI client endpoints keep their own token checks.
	AppPassword string

	// PublicURL is the address AI clients reach Weave at, such as
	// https://weave.example.com. It is used in OAuth metadata. When empty it
	// is worked out from each request's Host and X-Forwarded-Proto headers.
	PublicURL string
	// OAuthPassword, when set, must be entered on the OAuth approval page
	// before a client gets access.
	OAuthPassword string
}

func New(st *store.Store, extractor ai.Extractor, distDir string) *Server {
	return &Server{store: st, extractor: extractor, distDir: distDir, oauth: newOAuthState(), logins: newLoginLimiter()}
}

// Handler returns the full HTTP handler: API routes plus the SPA fallback.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/state", s.getState)
	mux.HandleFunc("POST /api/workspaces", s.createWorkspace)
	mux.HandleFunc("PATCH /api/workspaces/{id}", s.updateWorkspace)
	mux.HandleFunc("POST /api/demo/reset", s.resetDemo)

	mux.HandleFunc("POST /api/projects", s.createProject)
	mux.HandleFunc("PATCH /api/projects/{id}", s.updateProject)
	mux.HandleFunc("DELETE /api/projects/{id}", s.deleteProject)

	mux.HandleFunc("POST /api/projects/{projectId}/knowledge", s.createKnowledge)
	mux.HandleFunc("PATCH /api/knowledge/{id}", s.updateKnowledge)
	mux.HandleFunc("DELETE /api/knowledge/{id}", s.deleteKnowledge)

	mux.HandleFunc("POST /api/projects/{projectId}/sources", s.createSource)
	mux.HandleFunc("POST /api/sources/{id}/extract", s.extractSource)
	mux.HandleFunc("DELETE /api/sources/{id}", s.deleteSource)

	mux.HandleFunc("POST /api/proposals/{id}/approve", s.approveProposal)
	mux.HandleFunc("POST /api/proposals/{id}/reject", s.rejectProposal)

	mux.HandleFunc("POST /api/integrations", s.createIntegration)
	mux.HandleFunc("POST /api/integrations/{id}/rotate", s.rotateIntegration)
	mux.HandleFunc("POST /api/integrations/{id}/revoke", s.revokeIntegration)
	mux.HandleFunc("PATCH /api/integrations/{id}", s.updateIntegration)

	mux.HandleFunc("GET /api/v1/projects/{projectId}/context", s.restGetContext)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/proposals", s.restPropose)

	mux.HandleFunc("POST /api/mcp", s.handleMCP)
	mux.HandleFunc("/api/mcp", mcpMethodNotAllowed)

	s.registerOAuthRoutes(mux)

	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /api/session", s.sessionInfo)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, errBody("Not found"))
	})
	mux.HandleFunc("/", s.serveSPA)

	return recoverMiddleware(s.requireLogin(mux))
}

// body is a decoded JSON request body. Handlers read it with the jsval
// helpers to keep the TypeScript server's loose coercion rules.
type body map[string]any

// readBody decodes a JSON object body. An empty or non-object body yields an
// empty map, as express.json() + `req.body ?? {}` did. It writes a 400/413
// response and returns false on malformed JSON or an oversized body.
func readBody(w http.ResponseWriter, r *http.Request) (body, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errBody("Request body too large"))
		} else {
			writeJSON(w, http.StatusBadRequest, errBody("Could not read request body"))
		}
		return nil, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return body{}, true
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		writeJSON(w, http.StatusBadRequest, errBody("Invalid JSON body"))
		return nil, false
	}
	m, ok := normalizeNumbers(v).(map[string]any)
	if !ok {
		return body{}, true
	}
	return body(m), true
}

// normalizeNumbers turns json.Number values into float64 (JavaScript numbers).
func normalizeNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, e := range t {
			t[k] = normalizeNumbers(e)
		}
		return t
	case []any:
		for i, e := range t {
			t[i] = normalizeNumbers(e)
		}
		return t
	default:
		return v
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		log.Printf("encode response: %v", err)
		http.Error(w, `{"error":"Internal server error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(bytes.TrimRight(buf.Bytes(), "\n"))
}

func errBody(msg string) map[string]string { return map[string]string{"error": msg} }

func internalError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeJSON(w, http.StatusInternalServerError, errBody("Internal server error"))
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				log.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
				writeJSON(w, http.StatusInternalServerError, errBody("Internal server error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// reply is what a handler wants sent once the database work is done.
// A zero status sends nothing: the handler replies later itself.
type reply struct {
	status int
	body   any
	save   bool // write the database back before responding
}

// saved replies with v after writing the database back.
func saved(status int, v any) reply { return reply{status: status, body: v, save: true} }

// readOnly replies with v without writing the database.
func readOnly(status int, v any) reply { return reply{status: status, body: v} }

// fail replies with {"error": msg} without writing the database.
func fail(status int, msg string) reply { return reply{status: status, body: errBody(msg)} }

// withDB runs fn with the store locked and the current database loaded, saves
// the database if the reply asks for it, and only then sends the reply.
// Errors loading or saving the database produce a 500 and return false.
func (s *Server) withDB(w http.ResponseWriter, fn func(db *model.Database) reply) bool {
	s.store.Lock()
	defer s.store.Unlock()
	db, err := s.store.Read()
	if err != nil {
		internalError(w, err)
		return false
	}
	rep := fn(db)
	if rep.save {
		if err := s.store.Write(db); err != nil {
			internalError(w, err)
			return false
		}
	}
	if rep.status != 0 {
		writeJSON(w, rep.status, rep.body)
	}
	return true
}

// newActivity builds an activity log entry. An empty projectID is stored as
// null, an empty projectName is omitted.
func newActivity(workspaceID, projectID, projectName, typ, actor, description, ts string) model.ActivityLog {
	var pid *string
	if projectID != "" {
		pid = model.Ptr(projectID)
	}
	return model.ActivityLog{
		ID:          store.GenerateID("act"),
		WorkspaceID: workspaceID,
		ProjectID:   pid,
		ProjectName: projectName,
		Type:        typ,
		Actor:       actor,
		Description: description,
		Timestamp:   ts,
	}
}
