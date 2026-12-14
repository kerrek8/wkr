package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func testDocx(t *testing.T, document string) []byte {
	t.Helper()
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	part, err := writer.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, document); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestRenderDocxReplacesKnownAndPreservesUnknown(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:p><w:r><w:t>{{card.title}} / {{unknown}}</w:t></w:r></w:p></w:body></w:document>`)
	output, err := renderDocx(input, map[string]string{"card.title": `A & B`})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
	if err != nil {
		t.Fatal(err)
	}
	part, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(part)
	part.Close()
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if !strings.Contains(text, "A &amp; B") || !strings.Contains(text, "{{unknown}}") {
		t.Fatalf("rendered XML = %q", text)
	}
}

func TestImportDocumentDataRejectsUnrecognizedForm(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Arbitrary title only</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	_, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err == nil || !strings.Contains(err.Error(), "unsupported_form") {
		t.Fatalf("importDocumentData error = %v, want unsupported_form", err)
	}
}
func TestImportDocumentDataRequiresFormHeadersInsideTables(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:body></w:document>`)
	_, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err == nil || !strings.Contains(err.Error(), "unsupported_form") {
		t.Fatalf("importDocumentData error = %v, want unsupported_form", err)
	}
}

func TestImportGoldenDOCX(t *testing.T) {
	dir := os.Getenv("VNIRO_GOLDEN_DIR")
	if dir == "" {
		t.Skip("VNIRO_GOLDEN_DIR is not set")
	}
	for _, fixture := range []struct {
		name             string
		want             bool
		tables           int
		sampleRows       int
		measurementCells int
		noDataValues     int
	}{
		{"Протокол исследований.docx", true, 2, -1, -1, 0},
		{"Приложение А  Форма 4  1 кв. 2022 г.docx", true, 4, 10, 100, 40},
		{"Приложение А.docx", true, 13, 16, 160, 64},
		{"Приложение 4 кв 2022.docx", true, 10, 16, 160, 64},
		{"ПТП_ВНИРО.docx", false, -1, -1, -1, -1},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(dir, fixture.name))
			if err != nil {
				t.Fatal(err)
			}
			got, err := recognizedImportForm(content)
			if err != nil {
				t.Fatal(err)
			}
			if got != fixture.want {
				t.Fatalf("recognizedImportForm() = %t, want %t", got, fixture.want)
			}
			if !fixture.want {
				return
			}
			tables, err := importTableRows(content)
			if err != nil {
				t.Fatal(err)
			}
			if len(tables) != fixture.tables {
				t.Errorf("table count = %d, want %d", len(tables), fixture.tables)
			}
			provenancePlan, planErr := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}})
			if planErr != nil {
				t.Fatal(planErr)
			}
			assertImportProvenance(t, tables, content, provenancePlan)
			if fixture.name == "Протокол исследований.docx" {
				plan, planErr := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}})
				if planErr != nil {
					t.Fatal(planErr)
				}
				if plan.Profile != "protocol" || len(plan.Cards) != 1 || len(plan.Cards[0].Samples) != 5 {
					samples := 0
					if len(plan.Cards) > 0 {
						samples = len(plan.Cards[0].Samples)
					}
					t.Errorf("protocol profile/cards/samples = %q/%d/%d, want protocol/1/5", plan.Profile, len(plan.Cards), samples)
				}
				methodCount := 0
				if len(plan.Cards) > 0 {
					methodCount = len(plan.Cards[0].Methods)
				}
				if methodCount != 2 {
					t.Errorf("protocol methods = %d, want 2", methodCount)
				}
				unparsedMethodValue := false
				for _, issue := range plan.Issues {
					if issue.Code != "unparsed_method_value" {
						continue
					}
					unparsedMethodValue = issue.Severity == "warning" && issue.Source.Paragraph > 0 &&
						issue.Source.Field == "card.method" && issue.Source.Raw != ""
				}
				if !unparsedMethodValue {
					t.Error("protocol's non-method value should remain visible as a source-linked warning")
				}
				unparsedProtocolDates := 0
				for _, issue := range plan.Issues {
					if issue.Code != "unparsed_protocol_date" {
						continue
					}
					if issue.Severity == "warning" && issue.Source.Paragraph > 0 && issue.Source.Raw != "" &&
						(issue.Source.Field == "card.catch_date_start" || issue.Source.Field == "card.analysis_date_start") {
						unparsedProtocolDates++
					}
				}
				if unparsedProtocolDates != 2 {
					t.Errorf("source-linked unparsed protocol dates = %d, want 2", unparsedProtocolDates)
				}
			}
			if fixture.sampleRows >= 0 {
				plan, planErr := importDocumentData(content, importProfile{name: "vniro-default", mapping: map[string]string{}})
				if planErr != nil {
					t.Fatal(planErr)
				}
				if plan.Profile != "appendix_a" || len(plan.Cards) != 1 {
					t.Fatalf("profile/cards = %q/%d", plan.Profile, len(plan.Cards))
				}
				if len(plan.Cards[0].Samples) != fixture.sampleRows {
					t.Errorf("planned samples = %d, want %d", len(plan.Cards[0].Samples), fixture.sampleRows)
				}
				plannedMeasurements, plannedNoData := 0, 0
				measurementColumns := make(map[int]int)
				indicatorCodes := make(map[int]string)
				for _, sample := range plan.Cards[0].Samples {
					for _, measurement := range sample.Measurements {
						plannedMeasurements++
						measurementColumns[measurement.Source.Column]++
						indicatorCodes[measurement.Source.Column] = measurement.IndicatorCode
						if measurement.Source.Table < 1 || measurement.Source.Row < 1 || measurement.Source.Column < 1 || measurement.RawDisplayValue == "" {
							t.Errorf("measurement missing source/raw data: %#v", measurement.Source)
						}
						if measurement.RawDisplayValue == "Нет данных" {
							plannedNoData++
						}
					}
				}
				if plannedMeasurements != fixture.measurementCells {
					t.Errorf("planned measurements = %d, want %d; columns=%v indicators=%v", plannedMeasurements, fixture.measurementCells, measurementColumns, indicatorCodes)
				}
				if plannedNoData != fixture.noDataValues {
					t.Errorf("planned no-data measurements = %d, want %d; columns=%v", plannedNoData, fixture.noDataValues, measurementColumns)
				}
			}
			sampleRows, measurementCells, noDataValues := 0, 0, 0
			for _, table := range tables {
				for _, row := range table {
					isSampleRow := false
					if len(row) >= 18 {
						if _, err := strconv.Atoi(strings.TrimSpace(row[0])); err == nil {
							sampleRows++
							measurementCells += 10
							isSampleRow = true
						}
					}
					if isSampleRow {
						for column := 7; column < 17; column++ {
							if strings.EqualFold(strings.TrimSpace(row[column]), "Нет данных") {
								noDataValues++
							}
						}
					}
				}
			}
			if fixture.sampleRows >= 0 && sampleRows != fixture.sampleRows {
				t.Errorf("numbered sample rows = %d, want %d", sampleRows, fixture.sampleRows)
			}
			if fixture.measurementCells >= 0 && measurementCells != fixture.measurementCells {
				t.Errorf("measurement cells = %d, want %d", measurementCells, fixture.measurementCells)
			}
			if noDataValues != fixture.noDataValues {
				t.Errorf("no-data measurement cells = %d, want %d", noDataValues, fixture.noDataValues)
			}
		})
	}
}

func assertImportProvenance(t *testing.T, tables [][][]string, content []byte, plan importPlan) {
	t.Helper()
	text, err := extractDocxText(content)
	if err != nil {
		t.Fatal(err)
	}
	paragraphs := strings.Split(text, "\n")
	assertCell := func(source importSource) string {
		t.Helper()
		if source.Table < 1 || source.Table > len(tables) || source.Row < 1 || source.Row > len(tables[source.Table-1]) {
			t.Error("import source points outside the source document")
			return ""
		}
		row := tables[source.Table-1][source.Row-1]
		if source.Column < 1 || source.Column > len(row) {
			t.Error("import source column points outside the source document")
			return ""
		}
		return strings.TrimSpace(row[source.Column-1])
	}
	assertParagraph := func(source importSource) {
		t.Helper()
		if source.Paragraph < 1 || source.Paragraph > len(paragraphs) ||
			!strings.Contains(paragraphs[source.Paragraph-1], source.Raw) {
			t.Error("import source paragraph does not contain its retained raw value")
		}
	}
	for cardIndex := range plan.Cards {
		card := &plan.Cards[cardIndex]
		for sampleIndex := range card.Samples {
			sample := &card.Samples[sampleIndex]
			for measurementIndex := range sample.Measurements {
				measurement := &sample.Measurements[measurementIndex]
				if source := measurement.Source; source.Raw == "" || strings.TrimSpace(measurement.RawDisplayValue) != assertCell(source) {
					t.Error("measurement preview value does not match its source coordinate")
				}
			}
			for findingIndex := range sample.Findings {
				finding := &sample.Findings[findingIndex]
				if source := finding.Source; source.Raw == "" || strings.TrimSpace(finding.Raw) != assertCell(source) {
					t.Error("finding preview value does not match its source coordinate")
				}
			}
		}
	}
	for issueIndex := range plan.Issues {
		issue := &plan.Issues[issueIndex]
		source := issue.Source
		if source.Raw == "" {
			t.Error("import issue lost its source value")
			continue
		}
		if source.Table > 0 {
			if source.Raw != assertCell(source) {
				t.Error("import issue source cell does not match its retained raw value")
			}
		} else {
			assertParagraph(source)
		}
	}
}

func TestImportTableRowsRejectsIncompleteVerticalMerge(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Header</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if _, err := importTableRows(input); err == nil {
		t.Fatal("importTableRows() accepted a vMerge continuation without an active merge")
	}
}
func TestImportDocumentDataBuildsStructuredAppendixPlan(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Показатели</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Pb (мг/кг)</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>0,13+0,04</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Нет данных</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	plan, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Profile != "appendix_a" || len(plan.Cards) != 1 || len(plan.Cards[0].Samples) != 1 {
		t.Fatalf("import plan = %#v", plan)
	}
	measurement := plan.Cards[0].Samples[0].Measurements[0]
	if measurement.IndicatorCode != "pb" || measurement.Unit != "мг/кг" || measurement.RawDisplayValue != "0,13+0,04" {
		t.Fatalf("measurement = %#v", measurement)
	}
	if measurement.Source.Table != 1 || measurement.Source.Row != 3 || measurement.Source.Column != 2 {
		t.Fatalf("measurement source = %#v", measurement.Source)
	}
}

func TestImportDocumentDataSplitsAppendixParasiteCellEntries(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Показатели</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Pb (мг / кг)</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>0,13+0,04</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразит A; Паразит B</w:t></w:r></w:p><w:p><w:r><w:t>Исследовано 13 экз.</w:t></w:r></w:p><w:p><w:r><w:t>Паразит C</w:t></w:r></w:p><w:p><w:r><w:t>Паразитов в мышцах не обнаружено.</w:t></w:r></w:p><w:p><w:r><w:t>Паразиты, найденные в других органах:</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	plan, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	findings := plan.Cards[0].Samples[0].Findings
	if len(findings) != 3 {
		t.Fatalf("findings = %#v", findings)
	}
	sourceRaw := "Паразит A; Паразит B\nИсследовано 13 экз.\nПаразит C\nПаразитов в мышцах не обнаружено.\nПаразиты, найденные в других органах:"
	for index, want := range []string{"Паразит A", "Паразит B", "Паразит C"} {
		if findings[index].Parasite != want || findings[index].Source.Raw != sourceRaw ||
			findings[index].Raw != sourceRaw || findings[index].Source.Row != 3 || findings[index].Source.Column != 3 {
			t.Errorf("finding %d = %#v, want %q at table 1 row 3 column 3", index, findings[index], want)
		}
	}
	if count := plan.Cards[0].Samples[0].ExaminedCount; count == nil || *count != 13 {
		t.Fatalf("examined count = %v, want 13", count)
	}
	if status := plan.Cards[0].Samples[0].ParasitesInMusclesAbsent; status == nil || !*status {
		t.Fatalf("parasites_in_muscles_absent = %v, want true", status)
	}
	measurement := plan.Cards[0].Samples[0].Measurements[0]
	if measurement.Unit != "мг/кг" {
		t.Fatalf("measurement unit = %q, want normalized mg/kg", measurement.Unit)
	}
}

func TestImportPlanFlagsUnparsedMeasurement(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Показатели</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Pb (мг/кг)</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>следы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Нет данных</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	plan, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Cards) != 1 || len(plan.Cards[0].Samples) != 1 {
		t.Fatalf("import plan = %#v", plan)
	}
	measurement := plan.Cards[0].Samples[0].Measurements[0]
	if measurement.RawDisplayValue != "следы" || measurement.NumericValue != nil {
		t.Fatalf("measurement = %#v", measurement)
	}
	if len(plan.Issues) != 1 || plan.Issues[0].Code != "unparsed_measurement" || plan.Issues[0].Severity != "warning" {
		t.Fatalf("import issues = %#v", plan.Issues)
	}
}
func TestImportDocumentDataParsesAppendixSampleFieldsAndFindings(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr>
<w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Количество исследованных экземпляров</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Масса</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Примечание</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Локализация</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Pb (мг/кг)</w:t></w:r></w:p></w:tc>
</w:tr><w:tr>
<w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Карась</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>2+</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>8</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>1,2 кг</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Примечание</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Паразит A</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Жабры</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>0,13</w:t></w:r></w:p></w:tc>
</w:tr></w:tbl></w:body></w:document>`)
	for header, want := range map[string]string{
		"Вид (форма) рыбы": "fish_species", "Возраст": "fish_age",
		"Количество исследованных экземпляров": "examined_count", "Масса": "sample_weight_or_size",
		"Примечание": "note", "Паразиты": "parasite", "Локализация": "localization",
	} {
		if got := importAppendixField(header); got != want {
			t.Errorf("importAppendixField(%q) = %q, want %q", header, got, want)
		}
	}
	plan, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Cards) != 1 || len(plan.Cards[0].Samples) != 1 {
		t.Fatalf("import plan = %#v", plan)
	}
	sample := plan.Cards[0].Samples[0]
	if sample.FishSpecies != "Карась" || sample.FishAge != "2+" || sample.ExaminedCount == nil || *sample.ExaminedCount != 8 {
		t.Fatalf("sample identity/count = %#v", sample)
	}
	if sample.SampleWeightOrSize != "1,2 кг" || sample.Note != "Примечание" {
		t.Fatalf("sample weight/note = %#v", sample)
	}
	if len(sample.Findings) != 1 || sample.Findings[0].Parasite != "Паразит A" || sample.Findings[0].Localization != "Жабры" {
		t.Fatalf("sample findings = %#v", sample.Findings)
	}
	if sample.Findings[0].Source.Table != 1 || sample.Findings[0].Source.Row != 2 || sample.Findings[0].Source.Column != 7 {
		t.Fatalf("finding source = %#v", sample.Findings[0].Source)
	}
}
func TestImportDocumentDataParsesProtocolMethods(t *testing.T) {
	input := testDocx(t, `<w:document><w:body>
<w:p><w:r><w:t>card_number: QA-42</w:t></w:r></w:p>
<w:p><w:r><w:t>Дата отбора: 01.02.2024</w:t></w:r></w:p>
<w:p><w:r><w:t>Дата анализа: 03.02.2024 - 04.02.2024</w:t></w:r></w:p>
<w:p><w:r><w:t>Методы: метод A, метод B, 12.02.2024</w:t></w:r></w:p>
<w:tbl><w:tr>
<w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc>
</w:tr><w:tr>
<w:tc><w:p><w:r><w:t>Карась</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>4</w:t></w:r></w:p></w:tc>
<w:tc><w:p><w:r><w:t>Паразит A</w:t></w:r></w:p></w:tc>
</w:tr></w:tbl></w:body></w:document>`)
	plan, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{"card_number": "card_number"}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Profile != "protocol" || len(plan.Cards) != 1 || len(plan.Cards[0].Methods) != 2 {
		t.Fatalf("protocol methods = %#v", plan)
	}
	if plan.Cards[0].Methods[0].Name != "метод A" || plan.Cards[0].Methods[1].Name != "метод B" {
		t.Fatalf("protocol methods = %#v", plan.Cards[0].Methods)
	}
	card := plan.Cards[0]
	if card.CardNumber != "QA-42" {
		t.Errorf("card number = %q, want mapped value", card.CardNumber)
	}
	source, ok := card.Sources["card_number"]
	if !ok || source.Field != "card.card_number" || source.Paragraph < 1 || source.Raw != "QA-42" {
		t.Errorf("card number provenance = %#v", source)
	}
	if card.CatchDateStart != "2024-02-01" || card.CatchDateEnd != "2024-02-01" ||
		card.AnalysisDateStart != "2024-02-03" || card.AnalysisDateEnd != "2024-02-04" {
		t.Errorf("protocol dates = %q/%q and %q/%q", card.CatchDateStart, card.CatchDateEnd, card.AnalysisDateStart, card.AnalysisDateEnd)
	}
	for _, field := range []string{"catch_date_start", "catch_date_end", "analysis_date_start", "analysis_date_end"} {
		source, ok := card.DateSources[field]
		if !ok || source.Field != "card."+field || source.Paragraph < 1 || source.Raw == "" {
			t.Errorf("date provenance for %q = %#v", field, source)
		}
	}
	for _, method := range plan.Cards[0].Methods {
		if method.Source.Paragraph < 1 || method.Source.Field != "card.method" || method.Source.Raw == "" {
			t.Errorf("method provenance = %#v", method.Source)
		}
	}
}
func TestDocumentExaminedCountKeepsUnknownDistinctFromZero(t *testing.T) {
	if got := documentExaminedCount(pgtype.Int4{}); got != "" {
		t.Fatalf("unknown examined count = %q, want empty", got)
	}
	if got := documentExaminedCount(pgtype.Int4{Int32: 0, Valid: true}); got != "0" {
		t.Fatalf("zero examined count = %q, want 0", got)
	}
}

func TestMultiCardDocumentCombinesSamplesAndReportsMissingPrintFields(t *testing.T) {
	projections := []documentProjection{
		{Card: documentCardProjection{Title: "Card one"}, Samples: []documentSampleProjection{{FishSpecies: "Trout"}}},
		{Card: documentCardProjection{Title: "Card two"}, Samples: []documentSampleProjection{{}}},
	}
	printFields := map[string]string{
		"card.year": "2025", "card.quarter": "1", "organization.name": "Lab", "organization.city": "City",
		"region.name": "Region", "sample.zone": "Zone",
	}
	values, rows, rowCardIDs := multiCardDocumentData(projections, []int{11, 22}, printFields)
	if len(rows["samples"]) != 2 || rows["samples"][0]["card.title"] != "Card one" || rows["samples"][1]["card.title"] != "Card two" {
		t.Fatalf("sample rows = %#v", rows["samples"])
	}
	if rows["samples"][0]["row.number"] != "1" || rows["samples"][1]["row.number"] != "2" {
		t.Fatalf("sample row numbers = %q, %q", rows["samples"][0]["row.number"], rows["samples"][1]["row.number"])
	}
	fields := map[string]struct{}{
		"card.year": {}, "card.quarter": {}, "organization.name": {}, "organization.city": {}, "region.name": {},
		"sample.fish_species": {}, "sample.zone": {},
	}
	missing := missingAppendixAPrintFields(fields, values, rows["samples"], rowCardIDs, []int{11, 22})
	if len(missing) != 1 || missing[0].Field != "sample.fish_species" || missing[0].CardID != 22 {
		t.Fatalf("missing fields = %#v", missing)
	}
}

func TestDocumentTemplateContractFindsRepeatedSampleSection(t *testing.T) {
	content := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>{{#samples}}{{sample.fish_species}}{{/samples}}</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	fields, sections, err := documentTemplateContract(content)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["sample.fish_species"]; !ok {
		t.Fatalf("template fields = %#v", fields)
	}
	if _, ok := sections["samples"]; !ok {
		t.Fatalf("template sections = %#v", sections)
	}
}
