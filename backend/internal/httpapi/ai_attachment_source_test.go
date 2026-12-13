package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAIRAGSourcesRejectAttachmentsAndKeepCardDocumentSources(t *testing.T) {
	allowed := []aiSource{
		{ID: "chunk:7", Text: "verified card source", ResearchCardID: 2, Provenance: json.RawMessage(`{"research_card_id":2}`)},
		{ID: "chunk:8", Text: "verified document source", ResearchCardID: 2, GeneratedDocumentID: 4, Provenance: json.RawMessage(`{"generated_document_id":4}`)},
	}
	result := map[string]any{"sources": []any{
		map[string]any{"id": "chunk:7", "text": "tampered"},
		map[string]any{"id": "chunk:8", "generated_document_id": float64(99)},
	}}
	if err := constrainAISources(result, allowed); err != nil {
		t.Fatal(err)
	}
	selected, ok := result["sources"].([]aiSource)
	if !ok || len(selected) != 2 || selected[0].Text != "verified card source" ||
		selected[1].GeneratedDocumentID != 4 || string(selected[1].Provenance) != `{"generated_document_id":4}` {
		t.Fatalf("verified card/document sources were not retained: %#v", result["sources"])
	}

	attachment := map[string]any{"sources": []any{map[string]any{"id": "attachment:10", "attachment_id": float64(10)}}}
	if constrainAISources(attachment, allowed) == nil {
		t.Fatal("attachment source accepted")
	}
	encoded, err := json.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "attachment_id") {
		t.Fatalf("retired attachment provenance was exposed: %s", encoded)
	}
}
