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
		cardSamples   []int
		year, quarter int
		findingCount  int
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
			name: "Протокол исследований.docx", profile: "protocol", year: 2022, findingCount: 3,
			fish: "Тугун", fishSource: [3]int{2, 4, 1}, parasite: "Trichodina",
			findingSource: [3]int{2, 4, 3}, warnings: map[string]int{},
		},
		{
			name: "Приложение А  Форма 4  1 кв. 2022 г.docx", profile: "appendix_a", year: 2022, quarter: 1, cardSamples: []int{1, 1, 5, 1, 1, 1}, findingCount: 19,
			fish: "Ряпушка", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,057+0,019", value: 0.057, uncertainty: 0.019,
			parasite: "Triaenophorus", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{},
		},
		{
			name: "Приложение А.docx", profile: "appendix_a", year: 2022, quarter: 3, cardSamples: []int{1, 2, 5, 3, 5}, findingCount: 16,
			fish: "окунь пресноводный", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,066+0,022", value: 0.066, uncertainty: 0.022,
			parasite: "Proteocephalus", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{"inherited_organization": 3},
		},
		{
			name: "Приложение 4 кв 2022.docx", profile: "appendix_a", year: 2022, quarter: 4, cardSamples: []int{1, 2, 1, 1, 1, 1, 1, 2, 1, 1, 2, 1, 1}, findingCount: 26,
			fish: "плотва", fishSource: [3]int{1, 4, 7}, indicatorCode: "pb",
			measureSource: [3]int{1, 4, 8}, measureRaw: "0,13+\n0,04", value: 0.13, uncertainty: 0.04,
			parasite: "P. сyticola", findingSource: [3]int{1, 4, 18}, warnings: map[string]int{"inherited_organization": 3},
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
				if _, importErr := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}}); importErr == nil || !strings.Contains(importErr.Error(), "unsupported_form") {
					t.Fatalf("unsupported document error = %v, want unsupported_form", importErr)
				}
				return
			}
			plan, err := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}})
			if err != nil {
				t.Fatal(err)
			}
			wantCardCount, wantSampleCount := len(fixture.cardSamples), 0
			for _, count := range fixture.cardSamples {
				wantSampleCount += count
			}
			if fixture.profile == "protocol" {
				wantCardCount, wantSampleCount = 1, 5
			}
			if plan.Profile != fixture.profile || len(plan.Cards) != wantCardCount {
				t.Fatalf("profile/cards = %q/%d, want %q/%d", plan.Profile, len(plan.Cards), fixture.profile, wantCardCount)
			}
			foundCount, sampleCount := 0, 0
			for cardIndex, card := range plan.Cards {
				if len(fixture.cardSamples) > 0 && len(card.Samples) != fixture.cardSamples[cardIndex] {
					t.Errorf("card %d sample count = %d, want %d", cardIndex+1, len(card.Samples), fixture.cardSamples[cardIndex])
				}
				sampleCount += len(card.Samples)
				for _, plannedSample := range card.Samples {
					foundCount += len(plannedSample.Findings)
				}
			}
			if sampleCount != wantSampleCount || foundCount != fixture.findingCount {
				t.Errorf("planned samples/findings = %d/%d, want %d/%d", sampleCount, foundCount, wantSampleCount, fixture.findingCount)
			}
			for index, card := range plan.Cards {
				if card.Year != fixture.year || card.Quarter != fixture.quarter {
					t.Errorf("card %d report year/quarter = %d/%d, want %d/%d", index+1, card.Year, card.Quarter, fixture.year, fixture.quarter)
				}
			}
			sample, ok := goldenSampleAt(plan, fixture.fishSource)
			if !ok {
				t.Fatalf("no sample has source table/row %v", fixture.fishSource[:2])
			}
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
				if fixture.name == "Приложение 4 кв 2022.docx" {
					if sample.ExaminedCount == nil || *sample.ExaminedCount != 6 ||
						finding.Parasite != "P. сyticola" || finding.Localization != "Мышцы" ||
						finding.ExtensityPercent == nil || math.Abs(*finding.ExtensityPercent-33.33) > 1e-12 ||
						finding.IntensityMean == nil || math.Abs(*finding.IntensityMean-1) > 1e-12 ||
						finding.AmplitudeMin == nil || *finding.AmplitudeMin != 1 ||
						finding.AmplitudeMax == nil || *finding.AmplitudeMax != 1 || finding.AmplitudeSingle != nil ||
						finding.AbundanceIndex == nil || math.Abs(*finding.AbundanceIndex-0.33) > 1e-12 ||
						finding.AverageNumber == nil || math.Abs(*finding.AverageNumber-20) > 1e-12 {
						t.Errorf("IV-quarter sample 1 parasite metrics = %#v, examined %v; want P. сyticola in muscles, 6, 33.33, 1, 1–1, 0.33, 20",
							finding, sample.ExaminedCount)
					}
				}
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
func goldenSampleAt(plan importPlan, coordinate [3]int) (importSample, bool) {
	for cardIndex := range plan.Cards {
		for sampleIndex := range plan.Cards[cardIndex].Samples {
			sample := plan.Cards[cardIndex].Samples[sampleIndex]
			if sample.Source.Table == coordinate[0] && sample.Source.Row == coordinate[1] {
				return sample, true
			}
		}
	}
	return importSample{}, false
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
