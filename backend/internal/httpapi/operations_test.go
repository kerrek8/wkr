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

func TestImportTableRowsRejectsIncompleteVerticalMerge(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Header</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if _, err := importTableRows(input); err == nil {
		t.Fatal("importTableRows() accepted a vMerge continuation without an active merge")
	}
}
