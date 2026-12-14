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

const testWordNamespace = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

func TestValidateDocumentTemplateAcceptsSanitizedFixtures(t *testing.T) {
	for _, fixture := range []struct {
		name         string
		templateType string
	}{
		{name: "protocol.docx", templateType: templateTypeProtocol},
		{name: "appendix-a-q1.docx", templateType: templateTypeAppendixA},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join("testdata", "docx-templates", fixture.name))
			if err != nil {
				t.Fatal(err)
			}
			if err := validateDocumentTemplate(content, fixture.templateType); err != nil {
				t.Fatalf("validateDocumentTemplate() error = %v", err)
			}
			if fixture.templateType == templateTypeAppendixA {
				_, sections, err := documentTemplateContract(content)
				if err != nil {
					t.Fatal(err)
				}
				if _, ok := sections["samples"]; !ok {
					t.Fatal("sanitized Appendix A template has no repeated sample section")
				}
			}
		})
	}
}

func TestValidateDocumentTemplateRejectsUnknownAndMalformedPlaceholders(t *testing.T) {
	for _, test := range []struct {
		name     string
		document string
	}{
		{
			name:     "unknown field",
			document: `<w:document ` + testWordNamespace + `><w:body><w:p><w:r><w:t>{{card.unknown}}</w:t></w:r></w:p></w:body></w:document>`,
		},
		{
			name:     "unclosed placeholder",
			document: `<w:document ` + testWordNamespace + `><w:body><w:p><w:r><w:t>{{card.title</w:t></w:r></w:p></w:body></w:document>`,
		},
		{
			name:     "repeated section split across rows",
			document: `<w:document ` + testWordNamespace + `><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>{{#samples}}</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>{{sample.fish_species}}</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>{{/samples}}</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateDocumentTemplate(testDocx(t, test.document), templateTypeProtocol); err == nil {
				t.Fatal("validateDocumentTemplate() accepted invalid contract")
			}
		})
	}
}

func TestValidateDocumentTemplateRejectsMalformedDOCX(t *testing.T) {
	if err := validateDocumentTemplate([]byte("not a DOCX"), templateTypeProtocol); err == nil {
		t.Fatal("validateDocumentTemplate() accepted non-ZIP content")
	}
	if err := validateDocumentTemplate(testDocx(t, "<w:document>"), templateTypeProtocol); err == nil {
		t.Fatal("validateDocumentTemplate() accepted malformed XML")
	}
}

func TestRenderDocxWithRowsRepeatsTableRows(t *testing.T) {
	document := `<w:document ` + testWordNamespace + `><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>{{#sam</w:t></w:r><w:r><w:t>ples}}{{card.title}}: {{sample.fish_species}}{{/sam</w:t></w:r><w:r><w:t>ples}}</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`
	input := testDocx(t, document)
	if err := validateDocumentTemplate(input, templateTypeProtocol); err != nil {
		t.Fatalf("validateDocumentTemplate() rejected split repeated-row markers: %v", err)
	}
	output, err := renderDocxWithRows(input, map[string]string{"card.title": "Card"}, docxTemplateRows{
		"samples": {
			{"sample.fish_species": "Pike & perch"},
			{"sample.fish_species": "Salmon"},
		},
	})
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
	result, readErr := io.ReadAll(part)
	closeErr := part.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	text := string(result)
	if strings.Count(text, "<w:tr>") != 2 || strings.Contains(text, "{{#samples}}") || !strings.Contains(text, "Card: Pike &amp; perch") || !strings.Contains(text, "Card: Salmon") {
		t.Fatalf("rendered XML = %q", text)
	}
}
func TestRenderDocxReplacesPlaceholderSplitAcrossRuns(t *testing.T) {
	document := `<w:document ` + testWordNamespace + `><w:body><w:p><w:r><w:t>{{card.</w:t></w:r><w:r><w:t>title}}</w:t></w:r></w:p></w:body></w:document>`
	input := testDocx(t, document)
	if err := validateDocumentTemplate(input, templateTypeProtocol); err != nil {
		t.Fatalf("validateDocumentTemplate() rejected a placeholder split across runs: %v", err)
	}
	output, err := renderDocx(input, map[string]string{"card.title": "Title & report"})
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
	result, readErr := io.ReadAll(part)
	closeErr := part.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if !strings.Contains(string(result), "<w:t>Title &amp; report</w:t></w:r><w:r><w:t></w:t>") {
		t.Fatalf("rendered split placeholder = %q", result)
	}
}

func TestRenderDocxEnforcesOutputAndExpandedSizeLimits(t *testing.T) {
	input := testDocx(t, `<w:document `+testWordNamespace+`><w:body><w:p><w:r><w:t>{{card.title}}</w:t></w:r></w:p></w:body></w:document>`)
	limits := []struct {
		name        string
		archiveSize int64
		partSize    int64
		inputSize   int64
	}{
		{name: "archive output", archiveSize: 1, partSize: maxRenderedDocumentPartBytes, inputSize: maxRenderedDocumentInputBytes},
		{name: "rendered XML part", archiveSize: maxGeneratedDocumentBytes, partSize: 8, inputSize: maxRenderedDocumentInputBytes},
		{name: "expanded input", archiveSize: maxGeneratedDocumentBytes, partSize: maxRenderedDocumentPartBytes, inputSize: 1},
	}
	for _, limits := range limits {
		t.Run(limits.name, func(t *testing.T) {
			_, err := renderDocxWithLimits(input, map[string]string{"card.title": "Report"}, nil, limits.archiveSize, limits.partSize, limits.inputSize)
			if err != errDocumentTooLarge {
				t.Fatalf("renderDocxWithLimits() error = %v, want %v", err, errDocumentTooLarge)
			}
		})
	}
}

func TestDocumentProjectionBuildsRepeatedSampleAndFindingRows(t *testing.T) {
	projection := documentProjection{Samples: []documentSampleProjection{
		{
			FishSpecies:  "Pike",
			Measurements: []documentMeasurementProjection{{Code: "Pb", RawDisplayValue: "<0.01"}},
			Findings: []documentFindingProjection{
				{Name: "Parasite one", ExtensityPercent: "10"},
				{Name: "Parasite two", ExtensityPercent: "20"},
			},
		},
		{FishSpecies: "Perch"},
	}}
	rows := projection.templateRows()
	if len(rows["samples"]) != 2 || len(rows["findings"]) != 2 {
		t.Fatalf("repeated row counts = samples:%d findings:%d", len(rows["samples"]), len(rows["findings"]))
	}
	if rows["samples"][0]["sample.measurements.pb"] != "<0.01" || rows["samples"][1]["row.number"] != "2" {
		t.Fatalf("sample row values = %#v", rows["samples"])
	}
	if rows["findings"][1]["sample.fish_species"] != "Pike" || rows["findings"][1]["finding.parasite"] != "Parasite two" || rows["findings"][1]["sample.finding.prevalence"] != "20" {
		t.Fatalf("finding row values = %#v", rows["findings"])
	}
}
