package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"weave/internal/ai"
	"weave/internal/jsval"
	"weave/internal/model"
	"weave/internal/store"
)

// extractionTimeout bounds one AI extraction call.
const extractionTimeout = 3 * time.Minute

type sourceResponse struct {
	Source          model.Source              `json:"source"`
	Proposals       []model.KnowledgeProposal `json:"proposals"`
	ExtractionError string                    `json:"extractionError,omitempty"`
}

// extractionContext is detached from the request: like the Node server, an
// extraction that has started finishes and is recorded even if the browser
// disconnects.
func extractionContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), extractionTimeout)
}

func (s *Server) createSource(w http.ResponseWriter, r *http.Request) {
	b, okBody := readBody(w, r)
	if !okBody {
		return
	}
	projectID := r.PathValue("projectId")
	autoExtract := jsval.Truthy(b["autoExtract"])

	// Phase 1: store the source.
	var (
		source   model.Source
		project  model.Project
		existing []model.KnowledgeItem
		created  bool
	)
	stored := s.withDB(w, func(db *model.Database) reply {
		p := find(db.Projects, func(p *model.Project) bool { return p.ID == projectID })
		if p == nil {
			return fail(http.StatusNotFound, "Project not found")
		}
		title := strings.TrimSpace(jsval.String(b["title"]))
		content := strings.TrimSpace(jsval.String(b["originalContent"]))
		if title == "" || content == "" {
			return fail(http.StatusBadRequest, "Source title and content are required")
		}

		ref := strings.TrimSpace(jsval.String(b["originalContentRef"]))
		if ref == "" {
			ref = "manual-import/" + nonSlugChars.ReplaceAllString(strings.ToLower(title), "-")
		}
		status := "pending"
		if autoExtract {
			status = "processing"
		}
		now := store.Now()
		source = model.Source{
			ID:                 store.GenerateID("src"),
			ProjectID:          p.ID,
			Title:              title,
			SourceType:         stringOr(b["sourceType"], "text"),
			OriginalContent:    content,
			OriginalContentRef: ref,
			FileSizeBytes:      len(content),
			ProcessingStatus:   status,
			ExtractedCount:     0,
			ImportedAt:         now,
			LastProcessedAt:    nil,
		}
		db.Sources = model.Prepend(db.Sources, source)
		p.UpdatedAt = now
		db.Activities = model.Prepend(db.Activities, newActivity(p.WorkspaceID, p.ID, p.Name,
			"source_imported", ownerName,
			fmt.Sprintf(`Imported source "%s" (%s)`, source.Title, source.SourceType), now))

		project = *p
		existing = filter(db.KnowledgeItems, func(k model.KnowledgeItem) bool { return k.ProjectID == p.ID })
		created = true

		if !autoExtract {
			return saved(http.StatusCreated, sourceResponse{Source: source, Proposals: []model.KnowledgeProposal{}})
		}
		// Save now, reply after extraction.
		return reply{save: true}
	})
	if !stored || !created || !autoExtract {
		return
	}

	// Phase 2: extract without holding the store lock.
	ctx, cancel := extractionContext(r)
	defer cancel()
	candidates, extractErr := s.extractor.Extract(ctx, source, existing)

	// Phase 3: record the outcome.
	s.store.Lock()
	defer s.store.Unlock()
	db, err := s.store.Read()
	if err != nil {
		internalError(w, err)
		return
	}
	savedSource := find(db.Sources, func(x *model.Source) bool { return x.ID == source.ID })

	if extractErr != nil {
		if savedSource != nil {
			savedSource.ProcessingStatus = "failed"
			savedSource.ErrorMessage = extractErr.Error()
			if err := s.store.Write(db); err != nil {
				internalError(w, err)
				return
			}
			source = *savedSource
		}
		writeJSON(w, http.StatusCreated, sourceResponse{
			Source: source, Proposals: []model.KnowledgeProposal{}, ExtractionError: extractErr.Error(),
		})
		return
	}

	proposals := addProposals(db, project.ID, source, candidates)
	doneAt := store.Now()
	if savedSource != nil {
		savedSource.ProcessingStatus = "processed"
		savedSource.ExtractedCount = len(proposals)
		savedSource.LastProcessedAt = model.Ptr(doneAt)
		savedSource.ErrorMessage = ""
		source = *savedSource
	}
	db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
		project.Name, "source_processed", extractorName,
		fmt.Sprintf(`Extracted %d knowledge proposals from "%s"`, len(proposals), source.Title), doneAt))
	if err := s.store.Write(db); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sourceResponse{Source: source, Proposals: proposals})
}

func (s *Server) extractSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// Phase 1: mark the source as processing.
	var (
		source   model.Source
		project  model.Project
		existing []model.KnowledgeItem
		started  bool
	)
	stored := s.withDB(w, func(db *model.Database) reply {
		src := find(db.Sources, func(x *model.Source) bool { return x.ID == id })
		if src == nil {
			return fail(http.StatusNotFound, "Source not found")
		}
		p := find(db.Projects, func(p *model.Project) bool { return p.ID == src.ProjectID })
		if p == nil {
			return fail(http.StatusNotFound, "Parent project not found")
		}
		src.ProcessingStatus = "processing"
		src.ErrorMessage = ""
		source, project = *src, *p
		existing = filter(db.KnowledgeItems, func(k model.KnowledgeItem) bool { return k.ProjectID == p.ID })
		started = true
		return reply{save: true}
	})
	if !stored || !started {
		return
	}

	// Phase 2: extract without holding the store lock.
	ctx, cancel := extractionContext(r)
	defer cancel()
	candidates, extractErr := s.extractor.Extract(ctx, source, existing)

	// Phase 3: record the outcome.
	s.store.Lock()
	defer s.store.Unlock()
	db, err := s.store.Read()
	if err != nil {
		internalError(w, err)
		return
	}
	target := find(db.Sources, func(x *model.Source) bool { return x.ID == source.ID })
	if extractErr == nil && target == nil {
		extractErr = errors.New("Source was deleted during extraction")
	}

	if extractErr != nil {
		if target != nil {
			target.ProcessingStatus = "failed"
			target.ErrorMessage = extractErr.Error()
			if err := s.store.Write(db); err != nil {
				internalError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusBadGateway, errBody(extractErr.Error()))
		return
	}

	proposals := addProposals(db, project.ID, source, candidates)
	doneAt := store.Now()
	target.ProcessingStatus = "processed"
	target.ExtractedCount += len(proposals)
	target.LastProcessedAt = model.Ptr(doneAt)
	target.ErrorMessage = ""

	db.Activities = model.Prepend(db.Activities, newActivity(project.WorkspaceID, project.ID,
		project.Name, "source_processed", extractorName,
		fmt.Sprintf(`Processed "%s" into %d review proposals`, source.Title, len(proposals)), doneAt))
	if err := s.store.Write(db); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceResponse{Source: *target, Proposals: proposals})
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.withDB(w, func(db *model.Database) reply {
		if find(db.Sources, func(x *model.Source) bool { return x.ID == id }) == nil {
			return fail(http.StatusNotFound, "Source not found")
		}
		db.Sources = slices.DeleteFunc(db.Sources, func(x model.Source) bool { return x.ID == id })
		return saved(http.StatusOK, map[string]bool{"ok": true})
	})
}

// addProposals turns extraction candidates into pending proposals, adds them
// to the review queue and returns them in extraction order.
func addProposals(db *model.Database, projectID string, source model.Source, candidates []ai.Candidate) []model.KnowledgeProposal {
	created := make([]model.KnowledgeProposal, 0, len(candidates))
	for _, c := range candidates {
		var dup, con *model.KnowledgeItem
		if c.DuplicateItemID != "" {
			dup = find(db.KnowledgeItems, func(k *model.KnowledgeItem) bool { return k.ID == c.DuplicateItemID })
		}
		if c.ContradictsItemID != "" {
			con = find(db.KnowledgeItems, func(k *model.KnowledgeItem) bool { return k.ID == c.ContradictsItemID })
		}

		duplicates := []model.RelatedItem{}
		if dup != nil {
			reason := c.DuplicateReason
			if reason == "" {
				reason = "Overlaps existing project knowledge."
			}
			duplicates = append(duplicates, model.RelatedItem{ItemID: dup.ID, Title: dup.Title, Reason: reason})
		}
		contradictions := []model.RelatedItem{}
		proposalType := c.ProposalType
		if con != nil {
			reason := c.ContradictionReason
			if reason == "" {
				reason = "Conflicts with existing confirmed knowledge."
			}
			contradictions = append(contradictions, model.RelatedItem{ItemID: con.ID, Title: con.Title, Reason: reason})
			proposalType = "contradiction"
		}

		p := model.KnowledgeProposal{
			ID:                      store.GenerateID("prop"),
			ProjectID:               projectID,
			SourceID:                model.Ptr(source.ID),
			SourceTitle:             source.Title,
			SourceType:              source.SourceType,
			ProposedTitle:           c.ProposedTitle,
			ProposedContent:         c.ProposedContent,
			KnowledgeType:           c.KnowledgeType,
			ProposalType:            proposalType,
			Confidence:              c.Confidence,
			PotentialDuplicates:     duplicates,
			PotentialContradictions: contradictions,
			Excerpt:                 c.Excerpt,
			ProposedTags:            nonNilStrings(c.ProposedTags),
			ProposedBy:              extractorName,
			ReviewStatus:            "pending",
			CreatedAt:               store.Now(),
		}
		db.Proposals = model.Prepend(db.Proposals, p)
		created = append(created, p)
	}
	return created
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
