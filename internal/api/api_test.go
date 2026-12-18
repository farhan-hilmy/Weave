package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"weave/internal/ai"
	"weave/internal/model"
	"weave/internal/store"
)

type stubExtractor struct {
	candidates []ai.Candidate
	err        error
}

func (s *stubExtractor) Extract(context.Context, model.Source, []model.KnowledgeItem) ([]ai.Candidate, error) {
	return s.candidates, s.err
}

type harness struct {
	t     *testing.T
	h     http.Handler
	store *store.Store
	ext   *stubExtractor
	dist  string
}

// tempDir is t.TempDir without its strict cleanup: on Windows, antivirus or
// indexers briefly hold freshly written files open, which makes t.TempDir's
// RemoveAll fail the test. Removal is retried and then left to the OS.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "weave-api-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for attempt := range 10 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
		}
	})
	return dir
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := tempDir(t)
	st := store.New(filepath.Join(dir, "data"))
	ext := &stubExtractor{}
	dist := filepath.Join(dir, "dist")
	return &harness{t: t, h: New(st, ext, dist).Handler(), store: st, ext: ext, dist: dist}
}

func (h *harness) do(method, path string, body any, headers ...string) (int, map[string]any) {
	h.t.Helper()
	var rdr *bytes.Reader
	switch b := body.(type) {
	case nil:
		rdr = bytes.NewReader(nil)
	case string:
		rdr = bytes.NewReader([]byte(b))
	default:
		raw, _ := json.Marshal(b)
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 && strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			h.t.Fatalf("%s %s: invalid JSON response %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Code, out
}

func (h *harness) db() *model.Database {
	h.t.Helper()
	h.store.Lock()
	defer h.store.Unlock()
	db, err := h.store.Read()
	if err != nil {
		h.t.Fatal(err)
	}
	return db
}

func (h *harness) token(integrationID string) string {
	for _, in := range h.db().Integrations {
		if in.ID == integrationID {
			return in.TokenValue
		}
	}
	h.t.Fatalf("integration %s not found", integrationID)
	return ""
}

func expectStatus(t *testing.T, got, want int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %d, want %d (body %v)", got, want, body)
	}
}

func TestStateSeedsDemoWorkspace(t *testing.T) {
	h := newHarness(t)
	code, body := h.do("GET", "/api/state", nil)
	expectStatus(t, code, 200, body)

	ws := body["activeWorkspace"].(map[string]any)
	if ws["id"] != "ws_northstar" {
		t.Fatalf("active workspace = %v", ws["id"])
	}
	if n := len(body["projects"].([]any)); n != 3 {
		t.Fatalf("projects = %d, want 3", n)
	}
	if n := len(body["proposals"].([]any)); n != 5 {
		t.Fatalf("proposals = %d, want 5", n)
	}

	// Sandbox workspace has no projects: arrays must be [] not null.
	code, body = h.do("GET", "/api/state?workspaceId=ws_sandbox", nil)
	expectStatus(t, code, 200, body)
	for _, k := range []string{"projects", "sources", "knowledgeItems", "proposals", "versions", "integrations", "activities"} {
		if _, isArr := body[k].([]any); !isArr {
			t.Errorf("%s = %#v, want []", k, body[k])
		}
	}
}

func TestDatabaseFileKeepsTypeScriptShape(t *testing.T) {
	h := newHarness(t)
	h.do("GET", "/api/state", nil)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(h.dist), "data", "db.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		`"previousVerification": null`, // nullable fields stay null
		`"reviewedAt": null`,
		`"lastActivityAt": null`,
		`"potentialDuplicates": []`, // empty arrays stay []
	} {
		if !strings.Contains(s, want) {
			t.Errorf("db.json missing %s", want)
		}
	}
	if escapedAmp := `\` + "u0026"; strings.Contains(s, escapedAmp) || !strings.Contains(s, "Reuse & Cookie") {
		t.Error("db.json HTML-escapes '&'")
	}
	if strings.Contains(s, `"errorMessage"`) || strings.Contains(s, `"resultingKnowledgeItemId"`) {
		t.Error("db.json contains unset optional fields")
	}
}

func TestWorkspaceAndProjectLifecycle(t *testing.T) {
	h := newHarness(t)

	code, body := h.do("POST", "/api/workspaces", map[string]any{"name": "  "})
	expectStatus(t, code, 400, body)

	code, ws := h.do("POST", "/api/workspaces", map[string]any{"name": " My New -- Space! "})
	expectStatus(t, code, 201, ws)
	if ws["slug"] != "my-new-space" || ws["name"] != "My New -- Space!" {
		t.Fatalf("workspace = %v", ws)
	}
	wsID := ws["id"].(string)

	code, body = h.do("PATCH", "/api/workspaces/"+wsID, map[string]any{"name": " Renamed "})
	expectStatus(t, code, 200, body)
	if body["name"] != "Renamed" {
		t.Fatalf("renamed workspace = %v", body["name"])
	}

	code, body = h.do("POST", "/api/projects", map[string]any{"workspaceId": "nope", "name": "X"})
	expectStatus(t, code, 404, body)

	code, proj := h.do("POST", "/api/projects", map[string]any{
		"workspaceId": wsID, "name": " Apollo ", "description": " desc ", "tags": []any{" A ", "", 7},
	})
	expectStatus(t, code, 201, proj)
	if proj["summary"] != "desc" || proj["icon"] != "layers" || proj["status"] != "active" {
		t.Fatalf("project defaults wrong: %v", proj)
	}
	if tags := proj["tags"].([]any); len(tags) != 2 || tags[0] != "a" || tags[1] != "7" {
		t.Fatalf("tags = %v", tags)
	}
	projID := proj["id"].(string)

	code, body = h.do("PATCH", "/api/projects/"+projID, map[string]any{"status": "archived"})
	expectStatus(t, code, 200, body)
	if acts := h.db().Activities; acts[0].Type != "project_archived" || *acts[0].ProjectID != projID {
		t.Fatalf("latest activity = %+v", acts[0])
	}

	// Knowledge in the project is removed with it.
	code, body = h.do("POST", "/api/projects/"+projID+"/knowledge", map[string]any{"title": "T", "content": "C"})
	expectStatus(t, code, 201, body)
	code, body = h.do("DELETE", "/api/projects/"+projID, nil)
	expectStatus(t, code, 200, body)
	db := h.db()
	for _, k := range db.KnowledgeItems {
		if k.ProjectID == projID {
			t.Fatal("knowledge item survived project deletion")
		}
	}
	if db.Activities[0].ProjectID != nil {
		t.Fatalf("delete activity projectId = %v, want null", *db.Activities[0].ProjectID)
	}
}

func TestKnowledgeVersioning(t *testing.T) {
	h := newHarness(t)

	code, body := h.do("POST", "/api/projects/proj_atlas_auth/knowledge", map[string]any{"title": "x"})
	expectStatus(t, code, 400, body)
	code, body = h.do("POST", "/api/projects/missing/knowledge", map[string]any{"title": "x", "content": "y"})
	expectStatus(t, code, 404, body)

	code, item := h.do("POST", "/api/projects/proj_atlas_auth/knowledge", map[string]any{
		"title": "Use mTLS", "content": "Internal traffic uses mTLS.", "sourceId": "src_atlas_md_2", "excerpt": " ",
	})
	expectStatus(t, code, 201, item)
	ref := item["sourceReferences"].([]any)[0].(map[string]any)
	if ref["sourceId"] != "src_atlas_md_2" || ref["excerpt"] != "RFC-014: Dual-Validation Rollout & PKCE Spec" {
		t.Fatalf("source reference = %v", ref)
	}
	if item["knowledgeType"] != "fact" || item["verificationStatus"] != "confirmed" {
		t.Fatalf("defaults = %v / %v", item["knowledgeType"], item["verificationStatus"])
	}
	id := item["id"].(string)

	// Tag-only change: no new version.
	code, body = h.do("PATCH", "/api/knowledge/"+id, map[string]any{"tags": []any{"X"}})
	expectStatus(t, code, 200, body)
	if body["version"] != float64(1) {
		t.Fatalf("version after tag change = %v", body["version"])
	}

	code, body = h.do("PATCH", "/api/knowledge/"+id, map[string]any{"content": "Changed.", "verificationStatus": "inferred"})
	expectStatus(t, code, 200, body)
	if body["version"] != float64(2) {
		t.Fatalf("version = %v, want 2", body["version"])
	}
	v := h.db().Versions[0]
	if v.KnowledgeItemID != id || v.VersionNumber != 2 || v.ChangeDescription != "Updated to v2" ||
		v.PreviousVerification == nil || *v.PreviousVerification != "confirmed" {
		t.Fatalf("version record = %+v", v)
	}

	code, body = h.do("DELETE", "/api/knowledge/"+id, nil)
	expectStatus(t, code, 200, body)
	for _, v := range h.db().Versions {
		if v.KnowledgeItemID == id {
			t.Fatal("versions survived knowledge deletion")
		}
	}
}

func TestProposalReview(t *testing.T) {
	h := newHarness(t)

	code, body := h.do("POST", "/api/proposals/prop_atlas_1/approve", map[string]any{"title": " Edited title "})
	expectStatus(t, code, 200, body)
	item := body["knowledgeItem"].(map[string]any)
	prop := body["proposal"].(map[string]any)
	if item["title"] != "Edited title" || item["knowledgeType"] != "requirement" {
		t.Fatalf("knowledge item = %v", item)
	}
	if prop["reviewStatus"] != "approved" || prop["resultingKnowledgeItemId"] != item["id"] || prop["reviewedBy"] != ownerName {
		t.Fatalf("proposal = %v", prop)
	}

	code, body = h.do("POST", "/api/proposals/prop_atlas_1/approve", nil)
	expectStatus(t, code, 400, body)
	code, body = h.do("POST", "/api/proposals/prop_atlas_1/reject", nil)
	expectStatus(t, code, 400, body)

	code, body = h.do("POST", "/api/proposals/prop_atlas_2/reject", nil)
	expectStatus(t, code, 200, body)
	if body["reviewStatus"] != "rejected" {
		t.Fatalf("reject = %v", body)
	}
	code, body = h.do("POST", "/api/proposals/nope/reject", nil)
	expectStatus(t, code, 404, body)
}

func TestSourceImportWithExtraction(t *testing.T) {
	h := newHarness(t)
	h.ext.candidates = []ai.Candidate{
		{ProposedTitle: "A", ProposedContent: "a", KnowledgeType: "fact", ProposalType: "new", Confidence: 0.9,
			Excerpt: "e", ProposedTags: []string{"t"}, ContradictsItemID: "kn_atlas_1"},
		{ProposedTitle: "B", ProposedContent: "b", KnowledgeType: "idea", ProposalType: "update", Confidence: 0.7,
			Excerpt: "e", DuplicateItemID: "missing"},
	}

	code, body := h.do("POST", "/api/projects/proj_atlas_auth/sources", map[string]any{
		"title": "Design Notes!", "originalContent": "héllo", "autoExtract": true,
	})
	expectStatus(t, code, 201, body)
	src := body["source"].(map[string]any)
	if src["processingStatus"] != "processed" || src["extractedCount"] != float64(2) ||
		src["fileSizeBytes"] != float64(6) || src["originalContentRef"] != "manual-import/design-notes-" ||
		src["sourceType"] != "text" {
		t.Fatalf("source = %v", src)
	}
	props := body["proposals"].([]any)
	if len(props) != 2 {
		t.Fatalf("proposals = %d", len(props))
	}
	first := props[0].(map[string]any)
	if first["proposalType"] != "contradiction" || len(first["potentialContradictions"].([]any)) != 1 {
		t.Fatalf("first proposal = %v", first)
	}
	second := props[1].(map[string]any)
	if second["proposalType"] != "update" || len(second["potentialDuplicates"].([]any)) != 0 {
		t.Fatalf("second proposal = %v", second)
	}
	// Queue order matches unshift: last candidate first.
	if db := h.db(); db.Proposals[0].ProposedTitle != "B" || db.Activities[0].Type != "source_processed" {
		t.Fatalf("queue head = %s, activity = %s", db.Proposals[0].ProposedTitle, db.Activities[0].Type)
	}
}

func TestSourceImportExtractionFailure(t *testing.T) {
	h := newHarness(t)
	h.ext.err = errors.New("GEMINI_API_KEY is not configured.")

	code, body := h.do("POST", "/api/projects/proj_loom_billing/sources", map[string]any{
		"title": "T", "originalContent": "C", "autoExtract": true,
	})
	expectStatus(t, code, 201, body)
	if body["extractionError"] != "GEMINI_API_KEY is not configured." {
		t.Fatalf("extractionError = %v", body["extractionError"])
	}
	src := body["source"].(map[string]any)
	if src["processingStatus"] != "failed" || src["errorMessage"] != "GEMINI_API_KEY is not configured." {
		t.Fatalf("source = %v", src)
	}

	// Re-extract also fails, with 502.
	code, body = h.do("POST", "/api/sources/"+src["id"].(string)+"/extract", nil)
	expectStatus(t, code, 502, body)

	// Without autoExtract the source is just stored.
	code, body = h.do("POST", "/api/projects/proj_loom_billing/sources", map[string]any{"title": "T2", "originalContent": "C"})
	expectStatus(t, code, 201, body)
	if body["source"].(map[string]any)["processingStatus"] != "pending" || body["source"].(map[string]any)["lastProcessedAt"] != nil {
		t.Fatalf("source = %v", body["source"])
	}
	if _, has := body["extractionError"]; has {
		t.Fatal("unexpected extractionError")
	}
}

func TestReExtractAccumulatesCount(t *testing.T) {
	h := newHarness(t)
	h.ext.candidates = []ai.Candidate{{ProposedTitle: "A", ProposedContent: "a", KnowledgeType: "fact", ProposalType: "new"}}
	code, body := h.do("POST", "/api/sources/src_atlas_md_2/extract", nil)
	expectStatus(t, code, 200, body)
	if body["source"].(map[string]any)["extractedCount"] != float64(4) {
		t.Fatalf("extractedCount = %v, want 3+1", body["source"].(map[string]any)["extractedCount"])
	}
}

func TestIntegrationsAndRESTv1(t *testing.T) {
	h := newHarness(t)

	code, body := h.do("GET", "/api/v1/projects/proj_atlas_auth/context", nil)
	expectStatus(t, code, 401, body)
	code, body = h.do("GET", "/api/v1/projects/proj_atlas_auth/context", nil, "Authorization", "Bearer wrong")
	expectStatus(t, code, 401, body)

	tok := h.token("int_claude_desktop")
	auth := []string{"Authorization", "Bearer " + tok}

	// Claude Desktop has no access to Beacon.
	code, body = h.do("GET", "/api/v1/projects/proj_beacon_sync/context", nil, auth...)
	expectStatus(t, code, 403, body)

	code, body = h.do("GET", "/api/v1/projects/proj_atlas_auth/context", nil, auth...)
	expectStatus(t, code, 200, body)
	if body["knowledgeCount"] != float64(5) { // kn_atlas_6 is only inferred
		t.Fatalf("knowledgeCount = %v", body["knowledgeCount"])
	}
	db := h.db()
	if db.Activities[0].Type != "integration_accessed" || db.Activities[1].Type != "integration_connected" {
		t.Fatalf("activities = %s, %s", db.Activities[0].Type, db.Activities[1].Type)
	}

	// Loom is read-only for this credential.
	code, body = h.do("POST", "/api/v1/projects/proj_loom_billing/proposals", map[string]any{"title": "t", "content": "c"}, auth...)
	expectStatus(t, code, 403, body)
	code, body = h.do("POST", "/api/v1/projects/proj_atlas_auth/proposals", map[string]any{"title": "t"}, auth...)
	expectStatus(t, code, 400, body)
	code, body = h.do("POST", "/api/v1/projects/proj_atlas_auth/proposals", map[string]any{"title": "t", "content": "c"}, auth...)
	expectStatus(t, code, 201, body)
	p := body["proposal"].(map[string]any)
	if body["status"] != "queued_for_review" || p["sourceType"] != "mcp_client" || p["sourceId"] != nil {
		t.Fatalf("propose = %v", body)
	}

	// Revoke, then the token is refused.
	code, body = h.do("POST", "/api/integrations/int_claude_desktop/revoke", nil)
	expectStatus(t, code, 200, body)
	code, body = h.do("GET", "/api/v1/projects/proj_atlas_auth/context", nil, auth...)
	expectStatus(t, code, 403, body)

	// Rotate issues a new token and resets status.
	code, body = h.do("POST", "/api/integrations/int_claude_desktop/rotate", nil)
	expectStatus(t, code, 200, body)
	newTok := body["tokenValue"].(string)
	if newTok == tok || !strings.HasPrefix(newTok, "wv_live_") || len(newTok) != len("wv_live_")+40 {
		t.Fatalf("rotated token = %q", newTok)
	}
	if body["tokenPrefix"] != newTok[:12]+"..."+newTok[len(newTok)-4:] || body["connectionStatus"] != "disconnected" {
		t.Fatalf("rotate = %v", body)
	}

	code, body = h.do("POST", "/api/integrations", map[string]any{
		"workspaceId": "ws_northstar", "name": "Zed",
		"projectPermissions": []any{map[string]any{"projectId": "proj_atlas_auth", "access": "read"}, "junk"},
	})
	expectStatus(t, code, 201, body)
	if body["integrationType"] != "mcp" || body["clientLabel"] != "Custom AI Client" ||
		len(body["projectPermissions"].([]any)) != 1 || body["permissions"].([]any)[0] != "read_context" {
		t.Fatalf("integration = %v", body)
	}
}

func mcpCall(h *harness, token string, payload map[string]any) (int, map[string]any) {
	return h.do("POST", "/api/mcp", payload, "Authorization", "Bearer "+token)
}

func toolText(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	res, isObj := body["result"].(map[string]any)
	if !isObj {
		t.Fatalf("no result: %v", body)
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("tool text is not JSON: %q", text)
	}
	return out
}

func TestMCP(t *testing.T) {
	h := newHarness(t)

	code, body := h.do("POST", "/api/mcp", map[string]any{"jsonrpc": "2.0", "id": "abc", "method": "initialize"})
	expectStatus(t, code, 401, body)
	if body["id"] != "abc" || body["error"].(map[string]any)["code"] != float64(-32001) {
		t.Fatalf("auth error = %v", body)
	}

	tok := h.token("int_mcp_primary")

	code, body = mcpCall(h, tok, map[string]any{"jsonrpc": "2.0", "method": "initialize"})
	expectStatus(t, code, 200, body)
	if body["id"] != float64(1) || body["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize = %v", body)
	}
	if _, hasErr := body["error"]; hasErr {
		t.Fatal("initialize has error field")
	}

	code, body = mcpCall(h, tok, map[string]any{"id": 2, "method": "tools/list"})
	expectStatus(t, code, 200, body)
	if n := len(body["result"].(map[string]any)["tools"].([]any)); n != 4 {
		t.Fatalf("tools = %d", n)
	}

	_, body = mcpCall(h, tok, map[string]any{"id": 3, "method": "tools/call", "params": map[string]any{"name": "list_projects"}})
	if n := len(toolText(t, body)["projects"].([]any)); n != 3 {
		t.Fatalf("list_projects = %d", n)
	}

	_, body = mcpCall(h, tok, map[string]any{"id": 4, "method": "tools/call", "params": map[string]any{
		"name": "search_project_knowledge", "arguments": map[string]any{"projectId": "proj_atlas_auth", "query": "JWKS"},
	}})
	if n := len(toolText(t, body)["matches"].([]any)); n != 1 {
		t.Fatalf("search matches = %d", n)
	}

	_, body = mcpCall(h, tok, map[string]any{"id": 5, "method": "tools/call", "params": map[string]any{
		"name": "get_project_context", "arguments": map[string]any{"projectId": "proj_atlas_auth", "includeUnconfirmed": true},
	}})
	if ctx := toolText(t, body); ctx["knowledgeCount"] != float64(6) {
		t.Fatalf("context count = %v", ctx["knowledgeCount"])
	}

	// Beacon is read-only for this integration.
	_, body = mcpCall(h, tok, map[string]any{"id": 6, "method": "tools/call", "params": map[string]any{
		"name": "propose_knowledge", "arguments": map[string]any{"projectId": "proj_beacon_sync", "title": "t", "content": "c"},
	}})
	if body["error"].(map[string]any)["code"] != float64(-32003) {
		t.Fatalf("expected permission error: %v", body)
	}

	_, body = mcpCall(h, tok, map[string]any{"id": 7, "method": "tools/call", "params": map[string]any{
		"name": "propose_knowledge", "arguments": map[string]any{
			"projectId": "proj_atlas_auth", "title": "Access tokens use RS256 everywhere", "content": "c", "knowledgeType": "DECISION",
		},
	}})
	out := toolText(t, body)
	if out["status"] != "queued_for_review" {
		t.Fatalf("propose = %v", out)
	}
	db := h.db()
	p := db.Proposals[0]
	if p.ID != out["proposalId"] || p.KnowledgeType != "decision" || len(p.PotentialDuplicates) != 1 ||
		p.ProposedTags[0] != "mcp-proposed" {
		t.Fatalf("stored proposal = %+v", p)
	}
	if db.Activities[0].Type != "integration_accessed" || db.Activities[1].Type != "proposal_submitted" {
		t.Fatalf("activity order = %s, %s", db.Activities[0].Type, db.Activities[1].Type)
	}

	_, body = mcpCall(h, tok, map[string]any{"id": 8, "method": "tools/call", "params": map[string]any{"name": "bogus"}})
	if msg := body["error"].(map[string]any)["message"]; msg != "Project not found: " {
		t.Fatalf("unknown tool without project = %v", msg)
	}
	_, body = mcpCall(h, tok, map[string]any{"id": 9, "method": "nope"})
	if body["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatalf("unsupported method = %v", body)
	}
}

func TestMCPStreamableHTTPCompliance(t *testing.T) {
	h := newHarness(t)
	tok := h.token("int_mcp_primary")
	auth := []string{"Authorization", "Bearer " + tok}

	// Version negotiation: supported versions are echoed, unknown ones get the newest.
	for requested, want := range map[string]string{
		"2025-06-18": "2025-06-18", "2025-03-26": "2025-03-26", "2024-11-05": "2024-11-05", "1999-01-01": "2025-06-18",
	} {
		_, body := mcpCall(h, tok, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize",
			"params": map[string]any{"protocolVersion": requested}})
		if got := body["result"].(map[string]any)["protocolVersion"]; got != want {
			t.Errorf("initialize(%s) = %v, want %s", requested, got, want)
		}
	}

	// Notifications and client responses: 202, empty body, nothing logged.
	before := len(h.db().Activities)
	for _, msg := range []map[string]any{
		{"jsonrpc": "2.0", "method": "notifications/initialized"},
		{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": 3}},
		{"jsonrpc": "2.0", "id": 9, "result": map[string]any{}},
	} {
		raw, _ := json.Marshal(msg)
		req := httptest.NewRequest("POST", "/api/mcp", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
			t.Errorf("%v -> %d %q, want 202 empty", msg, rec.Code, rec.Body.String())
		}
	}
	if after := len(h.db().Activities); after != before {
		t.Errorf("notifications logged %d activities", after-before)
	}

	// Notifications still need a valid token.
	code, _ := h.do("POST", "/api/mcp", map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if code != http.StatusUnauthorized {
		t.Errorf("unauthenticated notification = %d, want 401", code)
	}

	// ping answers with an empty result.
	_, body := mcpCall(h, tok, map[string]any{"jsonrpc": "2.0", "id": "p1", "method": "ping"})
	if res, isObj := body["result"].(map[string]any); !isObj || len(res) != 0 || body["id"] != "p1" {
		t.Errorf("ping = %v", body)
	}

	// No event stream or sessions: GET and DELETE get 405 with Allow: POST.
	for _, method := range []string{"GET", "DELETE"} {
		req := httptest.NewRequest(method, "/api/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
			t.Errorf("%s /api/mcp = %d Allow=%q, want 405 Allow=POST", method, rec.Code, rec.Header().Get("Allow"))
		}
	}

	// MCP-Protocol-Version header: supported passes, unsupported is a 400.
	code, body = h.do("POST", "/api/mcp", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
		append(auth, "MCP-Protocol-Version", "2025-06-18")...)
	expectStatus(t, code, 200, body)
	code, body = h.do("POST", "/api/mcp", map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"},
		append(auth, "MCP-Protocol-Version", "2099-01-01")...)
	expectStatus(t, code, 400, body)
}

func TestConcurrentWritesAreSerialized(t *testing.T) {
	h := newHarness(t)
	h.do("GET", "/api/state", nil)
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, body := h.do("POST", "/api/projects/proj_atlas_auth/knowledge",
				map[string]any{"title": "T", "content": string(rune('a' + i))})
			if code != 201 {
				t.Errorf("status %d: %v", code, body)
			}
		}()
	}
	wg.Wait()
	if got := len(h.db().KnowledgeItems); got != 9+n {
		t.Fatalf("knowledge items = %d, want %d (lost updates)", got, 9+n)
	}
}

func TestBadRequests(t *testing.T) {
	h := newHarness(t)
	code, body := h.do("POST", "/api/workspaces", "{not json")
	expectStatus(t, code, 400, body)
	code, body = h.do("GET", "/api/unknown", nil)
	expectStatus(t, code, 404, body)
	// Express answered unmatched method+path pairs with 404 too.
	code, body = h.do("DELETE", "/api/state", nil)
	expectStatus(t, code, 404, body)
}

func TestSPAFallback(t *testing.T) {
	h := newHarness(t)

	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "/projects/abc", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "Build output not found") {
		t.Fatalf("no dist: %d %q", rec.Code, rec.Body.String())
	}

	if err := os.MkdirAll(filepath.Join(h.dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(h.dist, "index.html"), []byte("<html>app</html>"), 0o644)
	os.WriteFile(filepath.Join(h.dist, "assets", "app.js"), []byte("console.log(1)"), 0o644)
	os.WriteFile(filepath.Join(h.dist, ".secret"), []byte("nope"), 0o644)

	for path, want := range map[string]string{
		"/":              "<html>app</html>",
		"/projects/abc":  "<html>app</html>",
		"/assets/app.js": "console.log(1)",
		"/.secret":       "<html>app</html>",
	} {
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want %q", path, rec.Code, rec.Body.String(), want)
		}
	}
}
