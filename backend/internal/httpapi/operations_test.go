package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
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
		name string
		want bool
	}{
		{"Протокол исследований.docx", true},
		{"Приложение А  Форма 4  1 кв. 2022 г.docx", true},
		{"Приложение А.docx", true},
		{"Приложение 4 кв 2022.docx", true},
		{"ПТП_ВНИРО.docx", false},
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
		})
	}
}

func TestImportTableRowsRejectsIncompleteVerticalMerge(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Header</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if _, err := importTableRows(input); err == nil {
		t.Fatal("importTableRows() accepted a vMerge continuation without an active merge")
	}
}
