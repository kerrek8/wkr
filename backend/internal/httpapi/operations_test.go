package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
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

func TestImportDocumentDataUsesLabelledFields(t *testing.T) {
	input := testDocx(t, `<w:document><w:body><w:p><w:r><w:t>Card title</w:t></w:r></w:p><w:p><w:r><w:t>Card number: C-42</w:t></w:r></w:p><w:p><w:r><w:t>Research type: Field survey</w:t></w:r></w:p><w:p><w:r><w:t>Water body: Lake One</w:t></w:r></w:p><w:p><w:r><w:t>Fish age: 2</w:t></w:r></w:p></w:body></w:document>`)
	data, err := importDocumentData(input, importProfile{name: "vniro-default", mapping: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if data["title"] != "Card title Card number: C-42 Research type: Field survey Water body: Lake One Fish age: 2" || data["card_number"] != "C-42" || data["research_type"] != "Field survey" || data["water_body"] != "Lake One" || data["sample.fish_age"] != "2" {
		t.Fatalf("imported data = %#v", data)
	}
}
