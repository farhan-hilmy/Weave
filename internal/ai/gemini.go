// Package ai extracts knowledge proposals from project sources with Gemini.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"weave/internal/jsval"
	"weave/internal/model"
)

// Candidate is one extracted proposal, before it is turned into a
// KnowledgeProposal and stored.
type Candidate struct {
	ProposedTitle       string
	ProposedContent     string
	KnowledgeType       string
	ProposalType        string // new | update | contradiction
	Confidence          float64
	Excerpt             string
	ProposedTags        []string
	DuplicateItemID     string
	DuplicateReason     string
	ContradictsItemID   string
	ContradictionReason string
}

// Extractor turns a source into proposal candidates. Swappable in tests.
type Extractor interface {
	Extract(ctx context.Context, source model.Source, existing []model.KnowledgeItem) ([]Candidate, error)
}

var validKnowledgeTypes = map[string]bool{
	"fact": true, "decision": true, "requirement": true, "assumption": true,
	"constraint": true, "idea": true, "question": true,
}

const (
	DefaultModel   = "gemini-4-hydrogen"
	DefaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"

	systemInstruction = "You are the Weave Knowledge Extraction engine. You extract strictly grounded, traceable project knowledge proposals from raw conversations and documents without fabricating details."
)

// Gemini calls the Gemini generateContent REST endpoint.
type Gemini struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

func NewGemini(apiKey, modelName string) *Gemini {
	if modelName == "" {
		modelName = DefaultModel
	}
	return &Gemini{
		APIKey:  apiKey,
		Model:   modelName,
		BaseURL: DefaultBaseURL,
		HTTP:    &http.Client{Timeout: 3 * time.Minute},
	}
}

func (g *Gemini) Extract(ctx context.Context, source model.Source, existing []model.KnowledgeItem) ([]Candidate, error) {
	if g.APIKey == "" || g.APIKey == "MY_GEMINI_API_KEY" {
		return nil, errors.New("GEMINI_API_KEY is not configured. Add a valid Gemini API key in Settings > Secrets to run AI knowledge extraction.")
	}

	text, err := g.generate(ctx, buildPrompt(source, existing))
	if err != nil {
		return nil, err
	}
	return parseCandidates(text, source.Title)
}

func buildPrompt(source model.Source, existing []model.KnowledgeItem) string {
	var existingSummary string
	if len(existing) == 0 {
		existingSummary = "No existing confirmed knowledge items in this project yet."
	} else {
		var lines []string
		for _, i := range existing {
			if i.Status != "active" {
				continue
			}
			if len(lines) == 40 {
				break
			}
			lines = append(lines, fmt.Sprintf("- [%s] (%s, %s) \"%s\": %s",
				i.ID, i.KnowledgeType, i.VerificationStatus, i.Title, i.Content))
		}
		existingSummary = strings.Join(lines, "\n")
	}

	return fmt.Sprintf(`Analyze the following project source and extract structured project knowledge proposals.

Source Title: %s
Source Type: %s

Existing Project Knowledge Items (check for potential duplicates or contradictions):
%s

Source Content:
"""
%s
"""

Instructions:
1. Extract 2 to 8 distinct, high-signal project knowledge items (facts, decisions, requirements, assumptions, constraints, ideas, or open questions).
2. Keep each proposedTitle concise (5-12 words) and proposedContent self-contained and clear (1-3 sentences).
3. Include a verbatim short excerpt from the source content that supports each item.
4. Compare each item against Existing Project Knowledge Items:
   - If it closely overlaps an existing item ID, set duplicateItemId and duplicateReason.
   - If it conflicts with or proposes changing an existing item ID, set contradictsItemId, contradictionReason, and proposalType = "contradiction".
5. Assign a realistic confidence score between 0.55 and 0.99 based on how explicit the statement is in the source.`,
		source.Title, source.SourceType, existingSummary, truncateRunes(source.OriginalContent, 24000))
}

var responseSchema = map[string]any{
	"type": "ARRAY",
	"items": map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"proposedTitle":   map[string]any{"type": "STRING"},
			"proposedContent": map[string]any{"type": "STRING"},
			"knowledgeType": map[string]any{
				"type":        "STRING",
				"description": "One of: fact, decision, requirement, assumption, constraint, idea, question",
			},
			"proposalType": map[string]any{
				"type":        "STRING",
				"description": "One of: new, update, contradiction",
			},
			"confidence":          map[string]any{"type": "NUMBER"},
			"excerpt":             map[string]any{"type": "STRING"},
			"proposedTags":        map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
			"duplicateItemId":     map[string]any{"type": "STRING"},
			"duplicateReason":     map[string]any{"type": "STRING"},
			"contradictsItemId":   map[string]any{"type": "STRING"},
			"contradictionReason": map[string]any{"type": "STRING"},
		},
		"required": []string{
			"proposedTitle", "proposedContent", "knowledgeType", "proposalType",
			"confidence", "excerpt", "proposedTags",
		},
	},
}

type part struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type generateResponse struct {
	Candidates []struct {
		Content content `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// generate sends the prompt and returns the concatenated response text
// (non-thought parts of the first candidate), like the SDK's response.text.
func (g *Gemini) generate(ctx context.Context, prompt string) (string, error) {
	reqBody := map[string]any{
		"systemInstruction": content{Parts: []part{{Text: systemInstruction}}},
		"contents":          []content{{Role: "user", Parts: []part{{Text: prompt}}}},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json",
			"responseSchema":   responseSchema,
		},
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf("%s/models/%s:generateContent", strings.TrimRight(g.BaseURL, "/"), g.Model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.APIKey)
	req.Header.Set("User-Agent", "aistudio-build")

	resp, err := g.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemini request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read gemini response: %w", err)
	}

	var out generateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("gemini API error (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if resp.StatusCode >= 300 || out.Error != nil {
		msg := strings.TrimSpace(string(raw))
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", fmt.Errorf("gemini API error (HTTP %d): %s", resp.StatusCode, msg)
	}

	var sb strings.Builder
	if len(out.Candidates) > 0 {
		for _, p := range out.Candidates[0].Content.Parts {
			if !p.Thought {
				sb.WriteString(p.Text)
			}
		}
	}
	return sb.String(), nil
}

// parseCandidates validates and normalizes the model's JSON output the same
// way the TypeScript extractor did.
func parseCandidates(text, sourceTitle string) ([]Candidate, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "[]"
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("model returned invalid JSON: %w", err)
	}
	items, ok := parsed.([]any)
	if !ok {
		return nil, errors.New("Model returned an unexpected format during extraction.")
	}

	out := make([]Candidate, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok || !truthy(item["proposedTitle"]) || !truthy(item["proposedContent"]) {
			continue
		}

		kType := "fact"
		if v, ok := item["knowledgeType"]; ok && v != nil {
			kType = strings.ToLower(jsString(v))
		}
		if !validKnowledgeTypes[kType] {
			kType = "fact"
		}

		pType := "new"
		if s, _ := item["proposalType"].(string); s == "contradiction" || s == "update" {
			pType = s
		}

		conf := 0.82
		if f, ok := item["confidence"].(float64); ok {
			conf = f
		}
		conf = math.Min(0.99, math.Max(0.5, conf))
		conf = math.Round(conf*100) / 100

		excerpt := ""
		if v, ok := item["excerpt"]; ok && v != nil {
			excerpt = strings.TrimSpace(jsString(v))
		}
		if excerpt == "" {
			excerpt = sourceTitle
		}

		tags := []string{}
		if arr, ok := item["proposedTags"].([]any); ok {
			for _, t := range arr {
				if s := strings.ToLower(strings.TrimSpace(jsString(t))); s != "" {
					tags = append(tags, s)
				}
				if len(tags) == 5 {
					break
				}
			}
		}

		out = append(out, Candidate{
			ProposedTitle:       strings.TrimSpace(jsString(item["proposedTitle"])),
			ProposedContent:     strings.TrimSpace(jsString(item["proposedContent"])),
			KnowledgeType:       kType,
			ProposalType:        pType,
			Confidence:          conf,
			Excerpt:             excerpt,
			ProposedTags:        tags,
			DuplicateItemID:     optString(item["duplicateItemId"]),
			DuplicateReason:     optString(item["duplicateReason"]),
			ContradictsItemID:   optString(item["contradictsItemId"]),
			ContradictionReason: optString(item["contradictionReason"]),
		})
	}
	return out, nil
}

func optString(v any) string {
	if !truthy(v) {
		return ""
	}
	return strings.TrimSpace(jsString(v))
}

var (
	truthy        = jsval.Truthy
	jsString      = jsval.String
	truncateRunes = jsval.Truncate
)
