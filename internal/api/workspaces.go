package api

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"weave/internal/jsval"
	"weave/internal/model"
	"weave/internal/store"
)

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

type stateResponse struct {
	Workspaces      []model.Workspace         `json:"workspaces"`
	ActiveWorkspace *model.Workspace          `json:"activeWorkspace"`
	Projects        []model.Project           `json:"projects"`
	Sources         []model.Source            `json:"sources"`
	KnowledgeItems  []model.KnowledgeItem     `json:"knowledgeItems"`
	Proposals       []model.KnowledgeProposal `json:"proposals"`
	Versions        []model.KnowledgeVersion  `json:"versions"`
	Integrations    []model.Integration       `json:"integrations"`
	Activities      []model.ActivityLog       `json:"activities"`
}

func filter[T any](items []T, keep func(T) bool) []T {
	out := make([]T, 0, len(items))
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

// find returns a pointer to the first element matching pred, or nil.
func find[T any](items []T, pred func(*T) bool) *T {
	for i := range items {
		if pred(&items[i]) {
			return &items[i]
		}
	}
	return nil
}

func (s *Server) getState(w http.ResponseWriter, r *http.Request) {
	requested := r.URL.Query().Get("workspaceId")
	s.withDB(w, func(db *model.Database) reply {
		ws := find(db.Workspaces, func(w *model.Workspace) bool { return w.ID == requested })
		if ws == nil && len(db.Workspaces) > 0 {
			ws = &db.Workspaces[0]
		}
		if ws == nil {
			return readOnly(http.StatusOK, stateResponse{
				Workspaces: []model.Workspace{}, Projects: []model.Project{},
				Sources: []model.Source{}, KnowledgeItems: []model.KnowledgeItem{},
				Proposals: []model.KnowledgeProposal{}, Versions: []model.KnowledgeVersion{},
				Integrations: []model.Integration{}, Activities: []model.ActivityLog{},
			})
		}

		projects := filter(db.Projects, func(p model.Project) bool { return p.WorkspaceID == ws.ID })
		ids := make(map[string]bool, len(projects))
		for _, p := range projects {
			ids[p.ID] = true
		}
		return readOnly(http.StatusOK, stateResponse{
			Workspaces:      db.Workspaces,
			ActiveWorkspace: ws,
			Projects:        projects,
			Sources:         filter(db.Sources, func(x model.Source) bool { return ids[x.ProjectID] }),
			KnowledgeItems:  filter(db.KnowledgeItems, func(x model.KnowledgeItem) bool { return ids[x.ProjectID] }),
			Proposals:       filter(db.Proposals, func(x model.KnowledgeProposal) bool { return ids[x.ProjectID] }),
			Versions:        filter(db.Versions, func(x model.KnowledgeVersion) bool { return ids[x.ProjectID] }),
			Integrations:    filter(db.Integrations, func(x model.Integration) bool { return x.WorkspaceID == ws.ID }),
			Activities:      filter(db.Activities, func(x model.ActivityLog) bool { return x.WorkspaceID == ws.ID }),
		})
	})
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	name := strings.TrimSpace(jsval.String(b["name"]))
	if name == "" {
		writeJSON(w, http.StatusBadRequest, errBody("Workspace name is required"))
		return
	}
	s.withDB(w, func(db *model.Database) reply {
		ws := model.Workspace{
			ID:         store.GenerateID("ws"),
			Name:       name,
			Slug:       strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(name), "-"), "-"),
			OwnerID:    "usr_owner_1",
			OwnerName:  ownerName,
			OwnerEmail: ownerEmail,
			CreatedAt:  store.Now(),
		}
		db.Workspaces = append(db.Workspaces, ws)
		return saved(http.StatusCreated, ws)
	})
}

func (s *Server) updateWorkspace(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		ws := find(db.Workspaces, func(w *model.Workspace) bool { return w.ID == id })
		if ws == nil {
			return fail(http.StatusNotFound, "Workspace not found")
		}
		if jsval.Truthy(b["name"]) {
			ws.Name = strings.TrimSpace(jsval.String(b["name"]))
		}
		return saved(http.StatusOK, *ws)
	})
}

func (s *Server) resetDemo(w http.ResponseWriter, r *http.Request) {
	db, err := s.store.Reset()
	if err != nil {
		internalError(w, err)
		return
	}
	var wsID any
	if len(db.Workspaces) > 0 {
		wsID = db.Workspaces[0].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "workspaceId": wsID})
}

// ---- Projects ----

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	name := strings.TrimSpace(jsval.String(b["name"]))
	if !jsval.Truthy(b["workspaceId"]) || name == "" {
		writeJSON(w, http.StatusBadRequest, errBody("workspaceId and project name are required"))
		return
	}
	workspaceID, _ := b["workspaceId"].(string)

	s.withDB(w, func(db *model.Database) reply {
		ws := find(db.Workspaces, func(w *model.Workspace) bool { return w.ID == workspaceID })
		if ws == nil {
			return fail(http.StatusNotFound, "Workspace not found")
		}

		summarySrc := b["summary"]
		if summarySrc == nil {
			summarySrc = b["description"]
		}
		icon := "layers"
		if jsval.Truthy(b["icon"]) {
			icon = jsval.String(b["icon"])
		}
		tags := []string{}
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			tags = jsval.NormalizedTags(arr)
		}

		now := store.Now()
		project := model.Project{
			ID:          store.GenerateID("proj"),
			WorkspaceID: ws.ID,
			Name:        name,
			Description: strings.TrimSpace(jsval.String(b["description"])),
			Summary:     strings.TrimSpace(jsval.String(summarySrc)),
			Icon:        icon,
			Tags:        tags,
			Status:      "active",
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		db.Projects = model.Prepend(db.Projects, project)
		db.Activities = model.Prepend(db.Activities, newActivity(ws.ID, project.ID, project.Name,
			"project_created", ws.OwnerName, `Created project "`+project.Name+`"`, now))
		return saved(http.StatusCreated, project)
	})
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == id })
		if project == nil {
			return fail(http.StatusNotFound, "Project not found")
		}

		if name, isStr := b["name"].(string); isStr && strings.TrimSpace(name) != "" {
			project.Name = strings.TrimSpace(name)
		}
		if desc, isStr := b["description"].(string); isStr {
			project.Description = strings.TrimSpace(desc)
		}
		if summary, isStr := b["summary"].(string); isStr {
			project.Summary = strings.TrimSpace(summary)
		}
		if icon, isStr := b["icon"].(string); isStr {
			project.Icon = icon
		}
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			project.Tags = jsval.NormalizedTags(arr)
		}
		wasArchived := project.Status == "archived"
		if status, _ := b["status"].(string); status == "active" || status == "archived" {
			project.Status = status
		}
		now := store.Now()
		project.UpdatedAt = now

		typ, desc := "project_updated", `Updated settings for "`+project.Name+`"`
		if !wasArchived && project.Status == "archived" {
			typ, desc = "project_archived", `Archived project "`+project.Name+`"`
		}
		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
			project.Name, typ, ownerName, desc, now))
		return saved(http.StatusOK, *project)
	})
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == id })
		if project == nil {
			return fail(http.StatusNotFound, "Project not found")
		}
		removed := *project

		db.Projects = slices.DeleteFunc(db.Projects, func(p model.Project) bool { return p.ID == removed.ID })
		db.Sources = slices.DeleteFunc(db.Sources, func(x model.Source) bool { return x.ProjectID == removed.ID })
		db.KnowledgeItems = slices.DeleteFunc(db.KnowledgeItems, func(x model.KnowledgeItem) bool { return x.ProjectID == removed.ID })
		db.Proposals = slices.DeleteFunc(db.Proposals, func(x model.KnowledgeProposal) bool { return x.ProjectID == removed.ID })
		db.Versions = slices.DeleteFunc(db.Versions, func(x model.KnowledgeVersion) bool { return x.ProjectID == removed.ID })
		for i := range db.Integrations {
			in := &db.Integrations[i]
			in.ProjectPermissions = slices.DeleteFunc(in.ProjectPermissions,
				func(pp model.ProjectPermissionScope) bool { return pp.ProjectID == removed.ID })
		}

		db.Activities = model.Prepend(db.Activities, newActivity(removed.WorkspaceID, "", "",
			"project_archived", ownerName, `Permanently deleted project "`+removed.Name+`"`, store.Now()))
		return saved(http.StatusOK, map[string]bool{"ok": true})
	})
}
