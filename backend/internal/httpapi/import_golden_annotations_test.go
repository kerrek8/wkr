package httpapi

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportGoldenCoordinates(t *testing.T) {
	dir := os.Getenv("VNIRO_GOLDEN_DIR")
	if dir == "" {
		t.Skip("VNIRO_GOLDEN_DIR is not set")
	}
	fixtures := []struct {
		name          string
		profile       string
		sampleCount   int
		fish          string
		fishSource    [3]int
		indicatorCode string
		measureSource [3]int
		measureRaw    string
		value         float64
		uncertainty   float64
		parasite      string
		findingSource [3]int
		warnings      map[string]int
	}{
		{
			name: "Протокол исследований.docx", profile: "protocol", sampleCount: 5,
			fish: "Тугун", fishSource: [3]int{2, 4, 1}, parasite: "Trichodina",
			findingSource: [3]int{2, 4, 3}, warnings: map[string]int{"unparsed_method_value": 1, "unparsed_protocol_date": 2},
		},
		{
			name: "Приложение А  Форма 4  1 кв. 2022 г.docx", profile: "appendix_a", sampleCount: 10,
			fish: "Ряпушка", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,057+0,019", value: 0.057, uncertainty: 0.019,
			parasite: "Triaenophorus", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{},
		},
		{
			name: "Приложение А.docx", profile: "appendix_a", sampleCount: 16,
			fish: "окунь пресноводный", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,066+0,022", value: 0.066, uncertainty: 0.022,
			parasite: "Proteocephalus", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{},
		},
		{
			name: "Приложение 4 кв 2022.docx", profile: "appendix_a", sampleCount: 16,
			fish: "плотва", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,13+\n0,04", value: 0.13, uncertainty: 0.04,
			parasite: "", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{},
		},
		{name: "ПТП_ВНИРО.docx"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(dir, fixture.name))
			if err != nil {
				t.Fatal(err)
			}
			tables, err := importTableRows(content)
			if err != nil {
				t.Fatal(err)
			}
			if fixture.profile == "" {
				recognized, recognizeErr := recognizedImportForm(content)
				if recognizeErr != nil {
					t.Fatal(recognizeErr)
				}
				if recognized {
					t.Fatal("unsupported document was recognized as an import form")
				}
				return
			}
			plan, err := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Profile != fixture.profile || len(plan.Cards) != 1 || len(plan.Cards[0].Samples) != fixture.sampleCount {
				t.Fatalf("profile/cards/samples = %q/%d/%d, want %q/1/%d", plan.Profile, len(plan.Cards), len(plan.Cards[0].Samples), fixture.profile, fixture.sampleCount)
			}
			sample := plan.Cards[0].Samples[0]
			assertGoldenCoordinate(t, tables, fixture.fishSource, fixture.fish)
			if sample.FishSpecies != fixture.fish {
				t.Errorf("preview fish species = %q, want %q", sample.FishSpecies, fixture.fish)
			}
			if fixture.indicatorCode != "" {
				measurement, ok := findGoldenMeasurement(sample.Measurements, fixture.indicatorCode)
				if !ok {
					t.Fatalf("preview missing %q measurement", fixture.indicatorCode)
				}
				if measurement.Source.Table != fixture.measureSource[0] || measurement.Source.Row != fixture.measureSource[1] || measurement.Source.Column != fixture.measureSource[2] {
					t.Errorf("measurement source = %#v, want table/row/column %v", measurement.Source, fixture.measureSource)
				}
				assertGoldenCoordinate(t, tables, fixture.measureSource, fixture.measureRaw)
				if measurement.RawDisplayValue != fixture.measureRaw || measurement.NumericValue == nil || math.Abs(*measurement.NumericValue-fixture.value) > 1e-12 || measurement.UncertaintyValue == nil || math.Abs(*measurement.UncertaintyValue-fixture.uncertainty) > 1e-12 {
					t.Errorf("measurement preview = %#v, want raw=%q value=%v uncertainty=%v", measurement, fixture.measureRaw, fixture.value, fixture.uncertainty)
				}
			}
			if fixture.parasite == "" {
				if len(sample.Findings) != 0 {
					t.Fatalf("preview findings = %#v, want none for ambiguous source text", sample.Findings)
				}
				foundReview := false
				for _, issue := range plan.Issues {
					if issue.Code != "needs_review" || issue.Severity != "error" ||
						issue.Source.Table != fixture.findingSource[0] ||
						issue.Source.Row != fixture.findingSource[1] ||
						issue.Source.Column != fixture.findingSource[2] {
						continue
					}
					assertGoldenCoordinate(t, tables, fixture.findingSource, issue.Source.Raw)
					foundReview = true
					break
				}
				if !foundReview {
					t.Fatalf("ambiguous source at %v did not require review", fixture.findingSource)
				}
			} else {
				if len(sample.Findings) == 0 {
					t.Fatal("preview missing parasite finding")
				}
				finding := sample.Findings[0]
				if finding.Source.Table != fixture.findingSource[0] || finding.Source.Row != fixture.findingSource[1] || finding.Source.Column != fixture.findingSource[2] || !strings.Contains(strings.ToLower(finding.Raw), strings.ToLower(fixture.parasite)) {
					t.Errorf("finding = %#v, want coordinate %v and text containing %q", finding, fixture.findingSource, fixture.parasite)
				}
				assertGoldenCoordinate(t, tables, fixture.findingSource, finding.Raw)
			}
			gotWarnings := make(map[string]int)
			for _, issue := range plan.Issues {
				if issue.Severity == "warning" {
					gotWarnings[issue.Code]++
				}
			}
			if !equalGoldenCounts(gotWarnings, fixture.warnings) {
				t.Errorf("warning outcomes = %v, want %v", gotWarnings, fixture.warnings)
			}
		})
	}
}

func assertGoldenCoordinate(t *testing.T, tables [][][]string, coordinate [3]int, want string) {
	t.Helper()
	table, row, column := coordinate[0]-1, coordinate[1]-1, coordinate[2]-1
	if table < 0 || table >= len(tables) || row < 0 || row >= len(tables[table]) || column < 0 || column >= len(tables[table][row]) {
		t.Fatalf("golden coordinate %v is outside source document", coordinate)
	}
	if got := strings.TrimSpace(tables[table][row][column]); got != want {
		t.Errorf("source coordinate %v = %q, want %q", coordinate, got, want)
	}
}

func findGoldenMeasurement(measurements []importMeasurement, code string) (importMeasurement, bool) {
	for index := range measurements {
		if measurements[index].IndicatorCode == code {
			return measurements[index], true
		}
	}
	return importMeasurement{}, false
}

func equalGoldenCounts(got, want map[string]int) bool {
	if len(got) != len(want) {
		return false
	}
	for code, count := range want {
		if got[code] != count {
			return false
		}
	}
	return true
}
