package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"weave/internal/jsval"
	"weave/internal/model"
	"weave/internal/store"
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content []textContent `json:"content"`
}

var mcpTools = []map[string]any{
	{
		"name":        "list_projects",
		"description": "List Weave projects accessible to this integration credential.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	},
	{
		"name":        "get_project_context",
		"description": "Retrieve confirmed and active project knowledge items for a given projectId.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectId":          map[string]any{"type": "string"},
				"includeUnconfirmed": map[string]any{"type": "boolean"},
			},
			"required": []string{"projectId"},
		},
	},
	{
		"name":        "search_project_knowledge",
		"description": "Search project knowledge items by query string and optional knowledgeType.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectId":     map[string]any{"type": "string"},
				"query":         map[string]any{"type": "string"},
				"knowledgeType": map[string]any{"type": "string"},
			},
			"required": []string{"projectId", "query"},
		},
	},
	{
		"name":        "propose_knowledge",
		"description": "Submit a new knowledge proposal into the project review queue. Never directly modifies confirmed knowledge.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectId":     map[string]any{"type": "string"},
				"title":         map[string]any{"type": "string"},
				"content":       map[string]any{"type": "string"},
				"knowledgeType": map[string]any{"type": "string"},
				"tags":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"excerpt":       map[string]any{"type": "string"},
			},
			"required": []string{"projectId", "title", "content", "knowledgeType"},
		},
	},
}

// markUsed records that an integration made a request: it flips it to
// connected (logging the first connection) and logs actionNote, if any.
// projectID may be "" (no project).
func markUsed(db *model.Database, in *model.Integration, actionNote, projectID string) {
	now := store.Now()
	wasDisconnected := in.ConnectionStatus == "disconnected"
	in.ConnectionStatus = "connected"
	in.LastActivityAt = model.Ptr(now)
	in.RequestCount++

	if wasDisconnected {
		db.Activities = model.Prepend(db.Activities, newActivity(in.WorkspaceID, projectID, "",
			"integration_connected", in.Name,
			fmt.Sprintf("Established verified %s connection (%s)", strings.ToUpper(in.IntegrationType), in.ClientLabel), now))
	}
	if actionNote != "" {
		projectName := ""
		if projectID != "" {
			if p := find(db.Projects, func(p *model.Project) bool { return p.ID == projectID }); p != nil {
				projectName = p.Name
			}
		}
		db.Activities = model.Prepend(db.Activities, newActivity(in.WorkspaceID, projectID, projectName,
			"integration_accessed", in.Name, actionNote, now))
	}
}

// MCP protocol versions this server speaks, newest first. All use the
// Streamable HTTP transport as implemented here: one JSON-RPC message per
// POST, answered with a single JSON response (no server-sent events).
var mcpProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// negotiateProtocolVersion echoes the client's requested version when it is
// supported, and otherwise offers the newest one (the client then decides
// whether to continue).
func negotiateProtocolVersion(requested string) string {
	if slices.Contains(mcpProtocolVersions, requested) {
		return requested
	}
	return mcpProtocolVersions[0]
}

// mcpMethodNotAllowed answers GET and DELETE on the MCP endpoint. GET would
// open a server-to-client event stream and DELETE would end a session;
// Weave offers neither, and 405 tells clients to carry on with POST only.
func mcpMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Allow", http.MethodPost)
	writeJSON(w, http.StatusMethodNotAllowed, errBody("Use POST for MCP requests; this server does not offer a GET event stream or sessions."))
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}

	// Clients send the negotiated version on every request after initialize.
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !slices.Contains(mcpProtocolVersions, v) {
		writeJSON(w, http.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: b["id"], Error: &rpcError{
			Code: -32600, Message: "Unsupported MCP-Protocol-Version: " + v,
		}})
		return
	}

	s.store.Lock()
	defer s.store.Unlock()
	db, err := s.store.Read()
	if err != nil {
		internalError(w, err)
		return
	}

	in, status, msg := authenticate(db, r,
		"Missing or invalid Authorization: Bearer <token> header",
		"Invalid integration token",
		"Integration token has been revoked")
	if in == nil {
		if status == http.StatusUnauthorized {
			// Points OAuth clients (such as ChatGPT) at the sign-in flow.
			w.Header().Set("WWW-Authenticate",
				fmt.Sprintf(`Bearer resource_metadata="%s"`, s.resourceMetadataURL(r)))
		}
		writeJSON(w, status, rpcResponse{JSONRPC: "2.0", ID: b["id"], Error: &rpcError{Code: -32001, Message: msg}})
		return
	}

	method := jsval.String(b["method"])
	_, hasID := b["id"]

	// Notifications (no id) and responses to server requests need no reply:
	// acknowledge with 202 and an empty body.
	isNotification := !hasID && strings.HasPrefix(method, "notifications/")
	isResponse := method == "" && (b["result"] != nil || b["error"] != nil)
	if isNotification || isResponse {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Older Weave clients sent requests without an id; keep answering them.
	rpcID := b["id"]
	if rpcID == nil {
		rpcID = float64(1)
	}
	params, _ := b["params"].(map[string]any)

	resp, save := s.dispatchMCP(db, in, method, params)
	resp.JSONRPC = "2.0"
	resp.ID = rpcID
	if save {
		if err := s.store.Write(db); err != nil {
			internalError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func rpcFail(code int, msg string) (rpcResponse, bool) {
	return rpcResponse{Error: &rpcError{Code: code, Message: msg}}, false
}

func rpcText(v any) rpcResponse {
	text, err := store.MarshalIndent(v)
	if err != nil {
		resp, _ := rpcFail(-32603, "Internal error: "+err.Error())
		return resp
	}
	return rpcResponse{Result: toolResult{Content: []textContent{{Type: "text", Text: string(text)}}}}
}

// dispatchMCP handles one JSON-RPC call. It returns the response (without
// jsonrpc/id) and whether the database changed and must be saved.
func (s *Server) dispatchMCP(db *model.Database, in *model.Integration, method string, params map[string]any) (rpcResponse, bool) {
	switch method {
	case "initialize":
		markUsed(db, in, "MCP handshake initialized", "")
		return rpcResponse{Result: map[string]any{
			"protocolVersion": negotiateProtocolVersion(jsval.String(params["protocolVersion"])),
			"serverInfo":      map[string]any{"name": "weave-mcp-server", "version": "1.1.0"},
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		}}, true

	case "ping":
		return rpcResponse{Result: map[string]any{}}, false

	case "tools/list":
		markUsed(db, in, "", "")
		return rpcResponse{Result: map[string]any{"tools": mcpTools}}, true

	case "tools/call":
		toolName := jsval.String(params["name"])
		args, _ := params["arguments"].(map[string]any)
		return s.callTool(db, in, toolName, args)
	}
	return rpcFail(-32601, "Unsupported MCP method: "+method)
}

type mcpProjectSummary struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	UpdatedAt   string   `json:"updatedAt"`
}

type mcpContextProject struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

type mcpKnowledge struct {
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	Verification string   `json:"verification"`
	Title        string   `json:"title"`
	Content      string   `json:"content"`
	Tags         []string `json:"tags"`
	Version      int      `json:"version"`
	Sources      []string `json:"sources"`
}

func (s *Server) callTool(db *model.Database, in *model.Integration, toolName string, args map[string]any) (rpcResponse, bool) {
	allowed := make(map[string]bool, len(in.ProjectPermissions))
	for _, pp := range in.ProjectPermissions {
		allowed[pp.ProjectID] = true
	}

	if toolName == "list_projects" {
		projects := []mcpProjectSummary{}
		for _, p := range db.Projects {
			if p.WorkspaceID != in.WorkspaceID || p.Status != "active" {
				continue
			}
			if len(allowed) > 0 && !allowed[p.ID] {
				continue
			}
			projects = append(projects, mcpProjectSummary{
				ID: p.ID, Name: p.Name, Description: p.Description, Tags: p.Tags, UpdatedAt: p.UpdatedAt,
			})
		}
		markUsed(db, in, fmt.Sprintf("Listed %d accessible projects via MCP", len(projects)), "")
		return rpcText(map[string]any{"projects": projects}), true
	}

	projectID := jsval.String(args["projectId"])
	project := find(db.Projects, func(p *model.Project) bool {
		return p.ID == projectID && p.WorkspaceID == in.WorkspaceID
	})
	if project == nil {
		return rpcFail(-32602, "Project not found: "+projectID)
	}
	scope := scopeFor(in, projectID)
	if scope == nil {
		return rpcFail(-32003, "Integration lacks access to project "+project.Name)
	}

	switch toolName {
	case "get_project_context":
		includeUnconfirmed := jsval.Truthy(args["includeUnconfirmed"])
		knowledge := []mcpKnowledge{}
		for _, k := range db.KnowledgeItems {
			if k.ProjectID != projectID || k.Status != "active" {
				continue
			}
			if !includeUnconfirmed && k.VerificationStatus != "confirmed" {
				continue
			}
			sources := make([]string, 0, len(k.SourceReferences))
			for _, sr := range k.SourceReferences {
				sources = append(sources, sr.SourceTitle)
			}
			knowledge = append(knowledge, mcpKnowledge{
				ID: k.ID, Type: k.KnowledgeType, Verification: k.VerificationStatus,
				Title: k.Title, Content: k.Content, Tags: k.Tags, Version: k.Version, Sources: sources,
			})
		}
		markUsed(db, in, fmt.Sprintf("Retrieved %d context items from %s via MCP", len(knowledge), project.Name), projectID)
		return rpcText(struct {
			Project        mcpContextProject `json:"project"`
			KnowledgeCount int               `json:"knowledgeCount"`
			Knowledge      []mcpKnowledge    `json:"knowledge"`
		}{
			Project:        mcpContextProject{ID: project.ID, Name: project.Name, Summary: project.Summary, Tags: project.Tags},
			KnowledgeCount: len(knowledge),
			Knowledge:      knowledge,
		}), true

	case "search_project_knowledge":
		q := strings.ToLower(strings.TrimSpace(jsval.String(args["query"])))
		kType := ""
		if jsval.Truthy(args["knowledgeType"]) {
			kType = strings.ToLower(jsval.String(args["knowledgeType"]))
		}
		matches := []model.KnowledgeItem{}
		for _, k := range db.KnowledgeItems {
			if k.ProjectID != projectID || k.Status != "active" {
				continue
			}
			if kType != "" && k.KnowledgeType != kType {
				continue
			}
			if q == "" || strings.Contains(strings.ToLower(k.Title), q) ||
				strings.Contains(strings.ToLower(k.Content), q) ||
				slices.ContainsFunc(k.Tags, func(t string) bool { return strings.Contains(strings.ToLower(t), q) }) {
				matches = append(matches, k)
			}
		}
		markUsed(db, in, fmt.Sprintf(`Searched "%s" in %s (%d matches) via MCP`, q, project.Name, len(matches)), projectID)
		return rpcText(map[string]any{"matches": matches}), true

	case "propose_knowledge":
		if !slices.Contains(in.Permissions, "propose_knowledge") || scope.Access != "read_propose" {
			return rpcFail(-32003, "Integration lacks propose_knowledge permission for "+project.Name)
		}
		title := strings.TrimSpace(jsval.String(args["title"]))
		content := strings.TrimSpace(jsval.String(args["content"]))
		if title == "" || content == "" {
			return rpcFail(-32602, "title and content are required")
		}
		kType := "fact"
		if v := args["knowledgeType"]; v != nil {
			kType = jsval.String(v)
		}
		kType = strings.ToLower(kType)

		lowerTitle := strings.ToLower(title)
		duplicates := []model.RelatedItem{}
		for _, k := range db.KnowledgeItems {
			if k.ProjectID != projectID || k.Status != "active" {
				continue
			}
			lowerK := strings.ToLower(k.Title)
			if strings.Contains(lowerK, jsval.Truncate(lowerTitle, 12)) || strings.Contains(lowerTitle, jsval.Truncate(lowerK, 12)) {
				duplicates = append(duplicates, model.RelatedItem{
					ItemID: k.ID, Title: k.Title, Reason: "Similar title phrasing detected in project knowledge.",
				})
			}
		}

		excerpt := content
		if v := args["excerpt"]; v != nil {
			excerpt = jsval.String(v)
		}
		tags := []string{"mcp-proposed"}
		if arr, isArr := jsval.Array(args["tags"]); isArr {
			tags = jsval.Strings(arr)
		}

		now := store.Now()
		proposal := model.KnowledgeProposal{
			ID:                      store.GenerateID("prop"),
			ProjectID:               projectID,
			SourceID:                nil,
			SourceTitle:             in.Name + " Session",
			SourceType:              "mcp_client",
			ProposedTitle:           title,
			ProposedContent:         content,
			KnowledgeType:           kType,
			ProposalType:            "new",
			Confidence:              0.85,
			PotentialDuplicates:     duplicates,
			PotentialContradictions: []model.RelatedItem{},
			Excerpt:                 jsval.Truncate(excerpt, 240),
			ProposedTags:            tags,
			ProposedBy:              in.Name,
			ReviewStatus:            "pending",
			CreatedAt:               now,
		}
		db.Proposals = model.Prepend(db.Proposals, proposal)
		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, projectID,
			project.Name, "proposal_submitted", in.Name,
			fmt.Sprintf(`Proposed "%s" for human review via MCP`, title), now))
		markUsed(db, in, fmt.Sprintf(`Submitted proposal "%s" to %s via MCP`, title, project.Name), projectID)

		return rpcText(struct {
			Status     string `json:"status"`
			ProposalID string `json:"proposalId"`
			Message    string `json:"message"`
		}{
			Status:     "queued_for_review",
			ProposalID: proposal.ID,
			Message:    "Proposal added to the project Knowledge Review Queue. A human must approve it before it becomes confirmed project knowledge.",
		}), true
	}

	return rpcFail(-32601, "Unknown MCP tool: "+toolName)
}
