package httpapi

import (
	"testing"

	"github.com/vniro/web-mvp/backend/internal/store"
)

func TestDocumentProjectionKeepsOrderedRelatedRows(t *testing.T) {
	card := store.GetDocumentCardRow{CardNumber: "CARD-7", Title: "Document card"}
	samples := []store.ListDocumentSamplesRow{
		{ID: 10, FishSpecies: "Pike", FishCode: "PIKE"},
		{ID: 20, FishSpecies: "Perch", FishCode: "PERCH"},
	}
	measurements := []store.ListDocumentMeasurementsForCardRow{
		{FishSampleID: 10, ID: 100, Code: "Pb", Name: "Lead", NumericValue: "1.2", RawDisplayValue: "<0.01"},
		{FishSampleID: 20, ID: 200, Code: "Hg", Name: "Mercury", NumericValue: "2.5"},
		{FishSampleID: 20, ID: 201, Code: "Cd", Name: "Cadmium", TextValue: "trace"},
	}
	findings := []store.ListDocumentFindingsForCardRow{
		{FishSampleID: 10, ID: 300, Code: "P-1", Name: "Parasite one", Localization: "gill", InfectedCount: "2", ExtensityPercent: "10", IntensityMean: "1.5", AbundanceIndex: "0.15"},
		{FishSampleID: 10, ID: 301, Code: "P-2", Name: "Parasite two", Localization: "skin"},
		{FishSampleID: 20, ID: 400, Code: "P-3", Name: "Parasite three", Localization: "fins"},
	}

	projection, err := documentProjectionFromRows(card, samples, measurements, findings)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Samples) != 2 || len(projection.Samples[0].Measurements) != 1 || len(projection.Samples[1].Measurements) != 2 || len(projection.Samples[0].Findings) != 2 || len(projection.Samples[1].Findings) != 1 {
		t.Fatalf("projection rows = %#v", projection.Samples)
	}
	values := projection.values()
	for key, want := range map[string]string{
		"card.card_number":                        "CARD-7",
		"card.report_title":                       "Document card",
		"samples.fish_species":                    "Pike, Perch",
		"samples.0.fish_species":                  "Pike",
		"samples.1.fish_species":                  "Perch",
		"samples.0.measurements.0.value":          "<0.01",
		"samples.1.measurements.0.indicator_code": "Hg",
		"samples.1.measurements.1.indicator_code": "Cd",
		"samples.0.findings.0.parasite":           "Parasite one",
		"samples.0.findings.1.parasite":           "Parasite two",
		"samples.1.findings.0.localization":       "fins",
		"sample.measurements.pb":                  "<0.01",
		"sample.finding.prevalence":               "10",
		"sample.parasitology":                     "Parasite one, Parasite two",
		"samples.parasitology":                    "Parasite one, Parasite two, Parasite three",
		"samples.parasitology_summary":            "Parasite one, Parasite two, Parasite three",
	} {
		if got := values[key]; got != want {
			t.Errorf("projection value %q = %q, want %q", key, got, want)
		}
	}
}

func TestDocumentProjectionRejectsRelatedRowsWithoutSample(t *testing.T) {
	_, err := documentProjectionFromRows(
		store.GetDocumentCardRow{},
		[]store.ListDocumentSamplesRow{{ID: 1}},
		[]store.ListDocumentMeasurementsForCardRow{{ID: 2, FishSampleID: 99}},
		nil,
	)
	if err == nil {
		t.Fatal("expected mismatched measurement sample to fail")
	}
}
