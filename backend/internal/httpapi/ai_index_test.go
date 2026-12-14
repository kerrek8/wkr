package httpapi

import (
	"strings"
	"testing"
)

func TestCardIndexTextIncludesStructuredCardAndSampleData(t *testing.T) {
	text, err := cardIndexText(documentProjection{
		Card: documentCardProjection{CardNumber: "НИР-1", Title: "Карточка", Conclusion: "Заключение"},
		Samples: []documentSampleProjection{{
			FishSpecies: "Сёмга", FishAge: "2 года", ExaminedCount: "5", Weight: "10 кг", Note: "Примечание",
			Measurements: []documentMeasurementProjection{{Name: "Температура", RawDisplayValue: "5 °C"}},
			Findings:     []documentFindingProjection{{Name: "Паразит", Localization: "Жабры", InfectedCount: "2"}},
		}},
	})
	if err != nil {
		t.Fatalf("build card index text: %v", err)
	}
	for _, expected := range []string{"НИР-1", "Название: Карточка", "Заключение: Заключение", "Сёмга", "возраст: 2 года", "Температура: 5 °C", "паразит Паразит", "Жабры"} {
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
	if _, err := cardIndexText(documentProjection{Card: documentCardProjection{Title: strings.Repeat("x", maxCardIndexTextRunes+1)}}); err == nil {
		t.Fatal("oversized card field was accepted")
	}
}
