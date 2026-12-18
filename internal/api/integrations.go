package api

import (
	"fmt"
	"net/http"
	"strings"

	"weave/internal/jsval"
	"weave/internal/model"
	"weave/internal/store"
)

func (s *Server) createIntegration(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	name := strings.TrimSpace(jsval.String(b["name"]))
	if !jsval.Truthy(b["workspaceId"]) || name == "" {
		writeJSON(w, http.StatusBadRequest, errBody("workspaceId and integration name are required"))
		return
	}
	workspaceID, _ := b["workspaceId"].(string)

	s.withDB(w, func(db *model.Database) reply {
		ws := find(db.Workspaces, func(w *model.Workspace) bool { return w.ID == workspaceID })
		if ws == nil {
			return fail(http.StatusNotFound, "Workspace not found")
		}

		clientLabel := "Custom AI Client"
		if v := b["clientLabel"]; v != nil {
			clientLabel = jsval.String(v)
		}
		projectPermissions := []model.ProjectPermissionScope{}
		if arr, isArr := jsval.Array(b["projectPermissions"]); isArr {
			projectPermissions = toPermissionScopes(arr)
		}
		permissions := []string{"read_context"}
		if arr, isArr := jsval.Array(b["permissions"]); isArr {
			permissions = jsval.Strings(arr)
		}

		token, prefix := store.GenerateAPIToken()
		integration := model.Integration{
			ID:                 store.GenerateID("int"),
			WorkspaceID:        ws.ID,
			Name:               name,
			ClientLabel:        strings.TrimSpace(clientLabel),
			IntegrationType:    stringOr(b["integrationType"], "mcp"),
			ConnectionStatus:   "disconnected",
			ProjectPermissions: projectPermissions,
			Permissions:        permissions,
			TokenPrefix:        prefix,
			TokenValue:         token,
			LastActivityAt:     nil,
			RequestCount:       0,
			CreatedAt:          store.Now(),
		}
		db.Integrations = model.Prepend(db.Integrations, integration)
		return saved(http.StatusCreated, integration)
	})
}

func (s *Server) rotateIntegration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		in := find(db.Integrations, func(i *model.Integration) bool { return i.ID == id })
		if in == nil {
			return fail(http.StatusNotFound, "Integration not found")
		}
		in.TokenValue, in.TokenPrefix = store.GenerateAPIToken()
		in.ConnectionStatus = "disconnected"
		return saved(http.StatusOK, *in)
	})
}

func (s *Server) revokeIntegration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		in := find(db.Integrations, func(i *model.Integration) bool { return i.ID == id })
		if in == nil {
			return fail(http.StatusNotFound, "Integration not found")
		}
		in.ConnectionStatus = "revoked"
		db.Activities = model.Prepend(db.Activities, newActivity(in.WorkspaceID, "", "",
			"integration_revoked", ownerName,
			fmt.Sprintf(`Revoked integration credential for "%s"`, in.Name), store.Now()))
		return saved(http.StatusOK, *in)
	})
}

func (s *Server) updateIntegration(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		in := find(db.Integrations, func(i *model.Integration) bool { return i.ID == id })
		if in == nil {
			return fail(http.StatusNotFound, "Integration not found")
		}
		if arr, isArr := jsval.Array(b["projectPermissions"]); isArr {
			in.ProjectPermissions = toPermissionScopes(arr)
		}
		if arr, isArr := jsval.Array(b["permissions"]); isArr {
			in.Permissions = jsval.Strings(arr)
		}
		return saved(http.StatusOK, *in)
	})
}

// toPermissionScopes reads [{projectId, access}, ...] from an untyped array,
// skipping entries that are not objects.
func toPermissionScopes(arr []any) []model.ProjectPermissionScope {
	out := make([]model.ProjectPermissionScope, 0, len(arr))
	for _, e := range arr {
		m, isObj := e.(map[string]any)
		if !isObj {
			continue
		}
		out = append(out, model.ProjectPermissionScope{
			ProjectID: jsval.String(m["projectId"]),
			Access:    jsval.String(m["access"]),
		})
	}
	return out
}

// ---- External REST API v1 (for external AI assistants & live connection tests) ----

// authenticate finds the integration for the request's bearer token.
// On failure it returns a non-zero HTTP status and an error message.
func authenticate(db *model.Database, r *http.Request, missingMsg, invalidMsg, revokedMsg string) (*model.Integration, int, string) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, http.StatusUnauthorized, missingMsg
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	in := find(db.Integrations, func(i *model.Integration) bool { return i.TokenValue == token })
	if in == nil {
		return nil, http.StatusUnauthorized, invalidMsg
	}
	if in.ConnectionStatus == "revoked" {
		return nil, http.StatusForbidden, revokedMsg
	}
	return in, 0, ""
}

func authenticateREST(db *model.Database, r *http.Request) (*model.Integration, int, string) {
	return authenticate(db, r,
		"Missing Authorization: Bearer <token> header", "Invalid API token", "Credential has been revoked")
}

func scopeFor(in *model.Integration, projectID string) *model.ProjectPermissionScope {
	return find(in.ProjectPermissions, func(pp *model.ProjectPermissionScope) bool { return pp.ProjectID == projectID })
}

type restProject struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Summary     string   `json:"summary"`
	Tags        []string `json:"tags"`
	UpdatedAt   string   `json:"updatedAt"`
}

type restKnowledge struct {
	ID           string                  `json:"id"`
	Type         string                  `json:"type"`
	Verification string                  `json:"verification"`
	Title        string                  `json:"title"`
	Content      string                  `json:"content"`
	Tags         []string                `json:"tags"`
	Version      int                     `json:"version"`
	Sources      []model.SourceReference `json:"sources"`
}

type restContextResponse struct {
	Project        restProject     `json:"project"`
	KnowledgeCount int             `json:"knowledgeCount"`
	Knowledge      []restKnowledge `json:"knowledge"`
}

func (s *Server) restGetContext(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	s.withDB(w, func(db *model.Database) reply {
		in, status, msg := authenticateREST(db, r)
		if in == nil {
			return fail(status, msg)
		}
		project := find(db.Projects, func(p *model.Project) bool {
			return p.ID == projectID && p.WorkspaceID == in.WorkspaceID
		})
		if project == nil {
			return fail(http.StatusNotFound, "Project not found in authorized workspace")
		}
		if scopeFor(in, project.ID) == nil {
			return fail(http.StatusForbidden, "Credential does not have access to this project")
		}

		items := filter(db.KnowledgeItems, func(k model.KnowledgeItem) bool {
			return k.ProjectID == project.ID && k.Status == "active" && k.VerificationStatus == "confirmed"
		})

		now := store.Now()
		wasDisconnected := in.ConnectionStatus == "disconnected"
		in.ConnectionStatus = "connected"
		in.LastActivityAt = model.Ptr(now)
		in.RequestCount++

		if wasDisconnected {
			db.Activities = model.Prepend(db.Activities, newActivity(in.WorkspaceID, project.ID,
				project.Name, "integration_connected", in.Name,
				fmt.Sprintf("Established verified REST API connection (%s)", in.ClientLabel), now))
		}
		db.Activities = model.Prepend(db.Activities, newActivity(in.WorkspaceID, project.ID,
			project.Name, "integration_accessed", in.Name,
			fmt.Sprintf("Retrieved %d confirmed knowledge items via REST API", len(items)), now))

		knowledge := make([]restKnowledge, 0, len(items))
		for _, k := range items {
			knowledge = append(knowledge, restKnowledge{
				ID: k.ID, Type: k.KnowledgeType, Verification: k.VerificationStatus,
				Title: k.Title, Content: k.Content, Tags: k.Tags, Version: k.Version,
				Sources: k.SourceReferences,
			})
		}
		return saved(http.StatusOK, restContextResponse{
			Project: restProject{
				ID: project.ID, Name: project.Name, Description: project.Description,
				Summary: project.Summary, Tags: project.Tags, UpdatedAt: project.UpdatedAt,
			},
			KnowledgeCount: len(items),
			Knowledge:      knowledge,
		})
	})
}

func (s *Server) restPropose(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	projectID := r.PathValue("projectId")
	s.withDB(w, func(db *model.Database) reply {
		in, status, msg := authenticateREST(db, r)
		if in == nil {
			return fail(status, msg)
		}
		project := find(db.Projects, func(p *model.Project) bool {
			return p.ID == projectID && p.WorkspaceID == in.WorkspaceID
		})
		if project == nil {
			return fail(http.StatusNotFound, "Project not found")
		}
		if scope := scopeFor(in, project.ID); scope == nil || scope.Access != "read_propose" {
			return fail(http.StatusForbidden, "Credential lacks proposal write permission for this project")
		}

		title := strings.TrimSpace(jsval.String(b["title"]))
		content := strings.TrimSpace(jsval.String(b["content"]))
		if title == "" || content == "" {
			return fail(http.StatusBadRequest, "title and content are required")
		}

		excerptSrc := b["excerpt"]
		if excerptSrc == nil {
			excerptSrc = b["content"]
		}
		tags := []string{"api-proposed"}
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			tags = jsval.Strings(arr)
		}

		now := store.Now()
		proposal := model.KnowledgeProposal{
			ID:                      store.GenerateID("prop"),
			ProjectID:               project.ID,
			SourceID:                nil,
			SourceTitle:             in.Name + " REST Submission",
			SourceType:              "mcp_client",
			ProposedTitle:           title,
			ProposedContent:         content,
			KnowledgeType:           stringOr(b["knowledgeType"], "fact"),
			ProposalType:            "new",
			Confidence:              0.86,
			PotentialDuplicates:     []model.RelatedItem{},
			PotentialContradictions: []model.RelatedItem{},
			Excerpt:                 jsval.Truncate(jsval.String(excerptSrc), 220),
			ProposedTags:            tags,
			ProposedBy:              in.Name,
			ReviewStatus:            "pending",
			CreatedAt:               now,
		}

		db.Proposals = model.Prepend(db.Proposals, proposal)
		in.ConnectionStatus = "connected"
		in.LastActivityAt = model.Ptr(now)
		in.RequestCount++

		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
			project.Name, "proposal_submitted", in.Name,
			fmt.Sprintf(`Submitted proposal "%s" via REST API`, proposal.ProposedTitle), now))

		return saved(http.StatusCreated, map[string]any{"status": "queued_for_review", "proposal": proposal})
	})
}
