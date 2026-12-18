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

func (s *Server) createKnowledge(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	projectID := r.PathValue("projectId")
	s.withDB(w, func(db *model.Database) reply {
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == projectID })
		if project == nil {
			return fail(http.StatusNotFound, "Project not found")
		}

		title := strings.TrimSpace(jsval.String(b["title"]))
		content := strings.TrimSpace(jsval.String(b["content"]))
		if title == "" || content == "" {
			return fail(http.StatusBadRequest, "Title and content are required")
		}

		now := store.Now()
		var source *model.Source
		if sid, isStr := b["sourceId"].(string); isStr && sid != "" {
			source = find(db.Sources, func(x *model.Source) bool { return x.ID == sid })
		}
		var refs []model.SourceReference
		if source != nil {
			excerpt := strings.TrimSpace(jsval.String(b["excerpt"]))
			if excerpt == "" {
				excerpt = source.Title
			}
			refs = []model.SourceReference{{
				SourceID: source.ID, SourceTitle: source.Title, SourceType: source.SourceType,
				Excerpt: excerpt, Timestamp: now,
			}}
		} else {
			refs = []model.SourceReference{{
				SourceID: "manual", SourceTitle: "Manual Project Entry", SourceType: "text",
				Excerpt: "Authored directly inside Weave Knowledge Explorer.", Timestamp: now,
			}}
		}

		tags := []string{}
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			tags = jsval.NormalizedTags(arr)
		}

		item := model.KnowledgeItem{
			ID:                 store.GenerateID("kn"),
			ProjectID:          project.ID,
			Title:              title,
			Content:            content,
			KnowledgeType:      stringOr(b["knowledgeType"], "fact"),
			Status:             "active",
			VerificationStatus: stringOr(b["verificationStatus"], "confirmed"),
			SourceReferences:   refs,
			Tags:               tags,
			Version:            1,
			CreatedAt:          now,
			UpdatedAt:          now,
			CreatedBy:          ownerName,
		}

		db.KnowledgeItems = model.Prepend(db.KnowledgeItems, item)
		db.Versions = model.Prepend(db.Versions, model.KnowledgeVersion{
			ID:                store.GenerateID("ver"),
			KnowledgeItemID:   item.ID,
			ProjectID:         project.ID,
			VersionNumber:     1,
			NewTitle:          item.Title,
			NewContent:        item.Content,
			NewVerification:   item.VerificationStatus,
			ChangeDescription: "Created knowledge item manually",
			Actor:             ownerName,
			Timestamp:         now,
		})
		project.UpdatedAt = now
		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
			project.Name, "knowledge_created", ownerName,
			fmt.Sprintf(`Added %s "%s"`, item.KnowledgeType, item.Title), now))
		return saved(http.StatusCreated, item)
	})
}

func (s *Server) updateKnowledge(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		item := find(db.KnowledgeItems, func(k *model.KnowledgeItem) bool { return k.ID == id })
		if item == nil {
			return fail(http.StatusNotFound, "Knowledge item not found")
		}
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == item.ProjectID })
		if project == nil {
			return fail(http.StatusNotFound, "Parent project not found")
		}

		prevTitle, prevContent, prevVerification := item.Title, item.Content, item.VerificationStatus

		if v, isStr := b["title"].(string); isStr && strings.TrimSpace(v) != "" {
			item.Title = strings.TrimSpace(v)
		}
		if v, isStr := b["content"].(string); isStr && strings.TrimSpace(v) != "" {
			item.Content = strings.TrimSpace(v)
		}
		if v, isStr := b["knowledgeType"].(string); isStr {
			item.KnowledgeType = v
		}
		if v, isStr := b["verificationStatus"].(string); isStr {
			item.VerificationStatus = v
		}
		if v, _ := b["status"].(string); v == "active" || v == "archived" {
			item.Status = v
		}
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			item.Tags = jsval.NormalizedTags(arr)
		}

		now := store.Now()
		item.UpdatedAt = now
		project.UpdatedAt = now

		if prevTitle != item.Title || prevContent != item.Content || prevVerification != item.VerificationStatus {
			item.Version++
			desc := strings.TrimSpace(jsval.String(b["changeDescription"]))
			if desc == "" {
				desc = fmt.Sprintf("Updated to v%d", item.Version)
			}
			db.Versions = model.Prepend(db.Versions, model.KnowledgeVersion{
				ID:                   store.GenerateID("ver"),
				KnowledgeItemID:      item.ID,
				ProjectID:            project.ID,
				VersionNumber:        item.Version,
				PreviousTitle:        prevTitle,
				NewTitle:             item.Title,
				PreviousContent:      prevContent,
				NewContent:           item.Content,
				PreviousVerification: model.Ptr(prevVerification),
				NewVerification:      item.VerificationStatus,
				ChangeDescription:    desc,
				Actor:                ownerName,
				Timestamp:            now,
			})
		}

		typ, desc := "knowledge_updated", fmt.Sprintf(`Updated "%s" to v%d`, item.Title, item.Version)
		if item.Status == "archived" {
			typ, desc = "knowledge_archived", fmt.Sprintf(`Archived "%s"`, item.Title)
		}
		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
			project.Name, typ, ownerName, desc, now))
		return saved(http.StatusOK, *item)
	})
}

func (s *Server) deleteKnowledge(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		item := find(db.KnowledgeItems, func(k *model.KnowledgeItem) bool { return k.ID == id })
		if item == nil {
			return fail(http.StatusNotFound, "Knowledge item not found")
		}
		removed := *item
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == removed.ProjectID })

		db.KnowledgeItems = slices.DeleteFunc(db.KnowledgeItems, func(k model.KnowledgeItem) bool { return k.ID == removed.ID })
		db.Versions = slices.DeleteFunc(db.Versions, func(v model.KnowledgeVersion) bool { return v.KnowledgeItemID == removed.ID })

		if project != nil {
			db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
				project.Name, "knowledge_archived", ownerName,
				fmt.Sprintf(`Deleted knowledge item "%s"`, removed.Title), store.Now()))
		}
		return saved(http.StatusOK, map[string]bool{"ok": true})
	})
}

// ---- Proposals review queue ----

func (s *Server) approveProposal(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		proposal := find(db.Proposals, func(p *model.KnowledgeProposal) bool { return p.ID == id })
		if proposal == nil {
			return fail(http.StatusNotFound, "Proposal not found")
		}
		if proposal.ReviewStatus != "pending" {
			return fail(http.StatusBadRequest, "Proposal has already been reviewed")
		}
		project := find(db.Projects, func(p *model.Project) bool { return p.ID == proposal.ProjectID })
		if project == nil {
			return fail(http.StatusNotFound, "Project not found")
		}

		// Missing fields fall back to the proposal's own values.
		title := proposal.ProposedTitle
		if v, has := b["title"]; has && v != nil {
			title = jsval.String(v)
		}
		content := proposal.ProposedContent
		if v, has := b["content"]; has && v != nil {
			content = jsval.String(v)
		}
		knowledgeType := proposal.KnowledgeType
		if v, has := b["knowledgeType"]; has && v != nil {
			knowledgeType = jsval.String(v)
		}
		verification := "confirmed"
		if v, has := b["verificationStatus"]; has && v != nil {
			verification = jsval.String(v)
		}
		tags := slices.Clone(proposal.ProposedTags)
		if arr, isArr := jsval.Array(b["tags"]); isArr {
			tags = jsval.Strings(arr)
		}

		sourceID := "mcp"
		if proposal.SourceID != nil {
			sourceID = *proposal.SourceID
		}
		sourceType := proposal.SourceType
		if sourceType == "mcp_client" {
			sourceType = "other"
		}

		now := store.Now()
		item := model.KnowledgeItem{
			ID:                 store.GenerateID("kn"),
			ProjectID:          project.ID,
			Title:              strings.TrimSpace(title),
			Content:            strings.TrimSpace(content),
			KnowledgeType:      knowledgeType,
			Status:             "active",
			VerificationStatus: verification,
			SourceReferences: []model.SourceReference{{
				SourceID:    sourceID,
				SourceTitle: proposal.SourceTitle,
				SourceType:  sourceType,
				Excerpt:     proposal.Excerpt,
				Timestamp:   proposal.CreatedAt,
			}},
			Tags:      tags,
			Version:   1,
			CreatedAt: now,
			UpdatedAt: now,
			CreatedBy: ownerName,
		}

		db.KnowledgeItems = model.Prepend(db.KnowledgeItems, item)
		db.Versions = model.Prepend(db.Versions, model.KnowledgeVersion{
			ID:                store.GenerateID("ver"),
			KnowledgeItemID:   item.ID,
			ProjectID:         project.ID,
			VersionNumber:     1,
			NewTitle:          item.Title,
			NewContent:        item.Content,
			NewVerification:   item.VerificationStatus,
			ChangeDescription: "Approved proposal from " + proposal.ProposedBy,
			Actor:             ownerName,
			Timestamp:         now,
		})

		proposal.ReviewStatus = "approved"
		proposal.ReviewedAt = model.Ptr(now)
		proposal.ReviewedBy = model.Ptr(ownerName)
		proposal.ResultingKnowledgeItemID = item.ID
		project.UpdatedAt = now

		db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
			project.Name, "proposal_approved", ownerName,
			fmt.Sprintf(`Approved proposal "%s" into confirmed knowledge`, item.Title), now))

		return saved(http.StatusOK, map[string]any{"proposal": *proposal, "knowledgeItem": item})
	})
}

func (s *Server) rejectProposal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		proposal := find(db.Proposals, func(p *model.KnowledgeProposal) bool { return p.ID == id })
		if proposal == nil {
			return fail(http.StatusNotFound, "Proposal not found")
		}
		if proposal.ReviewStatus != "pending" {
			return fail(http.StatusBadRequest, "Proposal has already been reviewed")
		}

		now := store.Now()
		proposal.ReviewStatus = "rejected"
		proposal.ReviewedAt = model.Ptr(now)
		proposal.ReviewedBy = model.Ptr(ownerName)

		if project := find(db.Projects, func(p *model.Project) bool { return p.ID == proposal.ProjectID }); project != nil {
			db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
				project.Name, "proposal_rejected", ownerName,
				fmt.Sprintf(`Rejected proposal "%s"`, proposal.ProposedTitle), now))
		}
		return saved(http.StatusOK, *proposal)
	})
}

// stringOr returns String(v) when v is truthy, else def ((v as T) || def).
func stringOr(v any, def string) string {
	if jsval.Truthy(v) {
		return jsval.String(v)
	}
	return def
}
