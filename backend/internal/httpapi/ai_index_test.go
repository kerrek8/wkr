package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vniro/web-mvp/backend/internal/store"
)

func TestCardIndexTextIncludesStructuredCardAndSampleData(t *testing.T) {
	var card indexCard
	if err := json.Unmarshal([]byte(`{
		"card_number":"НИР-1","title":"Карточка","conclusion":"Заключение",
		"methods":[{"method":"Осмотр","note":"Источник метода"}],
		"samples":[{"fish_species":"Сёмга","fish_age":"2 года","examined_count":5,"sample_weight_or_size":"10 кг","note":"Примечание",
			"measurements":[{"indicator":"Температура","raw_display_value":"5 °C"},{"indicator":"Ртуть","numeric_value":0.1,"uncertainty_value":0.02,"raw_display_value":"старое значение"}],
			"parasitology_findings":[{"id":3,"parasite":"Паразит","infected_count":2}]}]}`), &card); err != nil {
		t.Fatal(err)
	}
	card.labels.Localizations = map[int]string{3: "Жабры"}
	text, err := cardIndexText(&card)
	if err != nil {
		t.Fatalf("build card index text: %v", err)
	}
	if strings.Contains(text, "старое значение") {
		t.Fatal("outdated raw display overrode current measurement")
	}
	for _, expected := range []string{"НИР-1", "Название: Карточка", "Заключение: Заключение", "Осмотр", "Источник метода", "Сёмга", "возраст: 2 года", "Температура: 5 °C", "Ртуть: 0.1 ± 0.02", "паразит Паразит", "Жабры"} {
		if !strings.Contains(text, expected) {
			t.Errorf("card index text %q does not contain %q", text, expected)
		}
	}
}

func TestSplitCardIndexTextUsesUnicodeChunksWithOverlap(t *testing.T) {
	chunks, err := splitCardIndexText(strings.Repeat("я", 1600))
	if err != nil {
		t.Fatalf("split card text: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks, want 3", len(chunks))
	}
	for i, chunk := range chunks {
		if runes := len([]rune(chunk)); runes == 0 || runes > cardIndexChunkCharacters {
			t.Errorf("chunk %d has %d runes", i, runes)
		}
		if i > 0 && (!strings.HasSuffix(chunks[i-1], strings.Repeat("я", cardIndexChunkOverlap)) || !strings.HasPrefix(chunk, strings.Repeat("я", cardIndexChunkOverlap))) {
			t.Errorf("chunk %d does not overlap its predecessor", i)
		}
	}
}

func TestCardIndexTextRejectsEmptyAndOversizedContent(t *testing.T) {
	if _, err := splitCardIndexText(" \n "); err == nil {
		t.Fatal("empty card text was accepted")
	}
	if _, err := splitCardIndexText(strings.Repeat("x", maxCardIndexTextRunes+1)); err == nil {
		t.Fatal("oversized card text was accepted")
	}
	if _, err := cardIndexText(&indexCard{Title: strings.Repeat("x", maxCardIndexTextRunes+1)}); err == nil {
		t.Fatal("oversized card field was accepted")
	}
}

func TestCardIndexRequiresCompleteVerifiedChunks(t *testing.T) {
	first := store.ListVisibleCardEmbeddingSourcesRow{SourceText: "head", ContentHash: chunkHash("head")}
	for _, invalid := range []struct {
		number     int32
		text, hash string
	}{
		{1, "unverified", chunkHash("tail")},
		{1, "tail", chunkHash("old")},
		{2, "tail", chunkHash("tail")},
	} {
		index := cardIndex{chunks: []string{"head", "tail"}, stored: []store.ListVisibleCardEmbeddingSourcesRow{first, {
			ChunkNumber: invalid.number, SourceText: invalid.text, ContentHash: invalid.hash,
		}}}
		if index.current() {
			t.Fatal("partial, tampered, or unordered index accepted")
		}
	}
}

func TestCardIndexRejectsIncompleteEmbeddingBatch(t *testing.T) {
	for _, tc := range []struct {
		name, status, model string
		vectors             [][]any
	}{
		{"missing vector", "succeeded", "local", [][]any{testVector()}},
		{"bad dimension", "succeeded", "local", [][]any{testVector(), testVector()[:383]}},
		{"partial result", "partial", "local", [][]any{testVector(), testVector()}},
		{"other model", "succeeded", "other", [][]any{testVector(), testVector()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, map[string]any{"status": tc.status, "pipeline_version": "embedding-v1", "model": tc.model, "dimensions": 384, "embeddings": tc.vectors})
			}))
			defer ai.Close()
			s := &server{aiURL: ai.URL}
			vectors, err := s.embedCardChunks(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody), aiRun{model: "local"}, []string{"first", "second"})
			if status, _ := aiFailureDetails(err); status != http.StatusBadGateway || len(vectors) != 0 {
				t.Fatalf("invalid batch: status=%d vectors=%d", status, len(vectors))
			}
		})
	}
}
