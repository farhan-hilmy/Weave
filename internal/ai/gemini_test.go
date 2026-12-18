package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"weave/internal/model"
)

func TestExtractRequiresAPIKey(t *testing.T) {
	for _, key := range []string{"", "MY_GEMINI_API_KEY"} {
		_, err := NewGemini(key, "").Extract(context.Background(), model.Source{}, nil)
		if err == nil || !strings.HasPrefix(err.Error(), "GEMINI_API_KEY is not configured") {
			t.Errorf("key %q: err = %v", key, err)
		}
	}
}

func TestExtractCallsGeminiAndNormalizes(t *testing.T) {
	var gotPath, gotKey string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey = r.URL.Path, r.Header.Get("x-goog-api-key")
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)

		modelOut := `[
			{"proposedTitle":" Keep RS256 ","proposedContent":" c ","knowledgeType":"DECISION","proposalType":"contradiction",
			 "confidence":1.5,"excerpt":"  ","proposedTags":[" A ","b","","c","d","e","f"],"contradictsItemId":" kn_1 "},
			{"proposedTitle":"x","proposedContent":"y","knowledgeType":"bogus","proposalType":"weird","confidence":"high"},
			{"proposedTitle":"","proposedContent":"dropped"},
			"not an object"
		]`
		json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
				map[string]any{"text": "thinking...", "thought": true},
				map[string]any{"text": modelOut},
			}}}},
		})
	}))
	defer srv.Close()

	g := NewGemini("k-123", "test-model")
	g.BaseURL = srv.URL
	src := model.Source{Title: "Src", SourceType: "markdown", OriginalContent: "body"}
	existing := []model.KnowledgeItem{
		{ID: "kn_1", Status: "active", KnowledgeType: "decision", VerificationStatus: "confirmed", Title: "T", Content: "C"},
		{ID: "kn_2", Status: "archived", Title: "Hidden"},
	}

	got, err := g.Extract(context.Background(), src, existing)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/models/test-model:generateContent" || gotKey != "k-123" {
		t.Fatalf("request path %q key %q", gotPath, gotKey)
	}
	prompt := gotBody["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(prompt, `- [kn_1] (decision, confirmed) "T": C`) || strings.Contains(prompt, "Hidden") {
		t.Fatalf("prompt existing-items section wrong:\n%s", prompt)
	}
	cfg := gotBody["generationConfig"].(map[string]any)
	if cfg["responseMimeType"] != "application/json" || cfg["responseSchema"].(map[string]any)["type"] != "ARRAY" {
		t.Fatalf("generationConfig = %v", cfg)
	}

	if len(got) != 2 {
		t.Fatalf("candidates = %d, want 2", len(got))
	}
	c := got[0]
	if c.ProposedTitle != "Keep RS256" || c.KnowledgeType != "decision" || c.ProposalType != "contradiction" ||
		c.Confidence != 0.99 || c.Excerpt != "Src" || c.ContradictsItemID != "kn_1" ||
		strings.Join(c.ProposedTags, ",") != "a,b,c,d,e" {
		t.Fatalf("first candidate = %+v", c)
	}
	c = got[1]
	if c.KnowledgeType != "fact" || c.ProposalType != "new" || c.Confidence != 0.82 || len(c.ProposedTags) != 0 {
		t.Fatalf("second candidate = %+v", c)
	}
}

func TestExtractSurfacesAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":{"code":403,"message":"API key not valid"}}`))
	}))
	defer srv.Close()
	g := NewGemini("k", "")
	g.BaseURL = srv.URL
	_, err := g.Extract(context.Background(), model.Source{}, nil)
	if err == nil || !strings.Contains(err.Error(), "API key not valid") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseCandidatesRejectsNonArray(t *testing.T) {
	if _, err := parseCandidates(`{"a":1}`, "t"); err == nil {
		t.Fatal("expected error for object output")
	}
	if got, err := parseCandidates("  ", "t"); err != nil || len(got) != 0 {
		t.Fatalf("empty output: %v %v", got, err)
	}
}
