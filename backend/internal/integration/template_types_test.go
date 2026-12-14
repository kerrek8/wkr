package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
)

func templateTestDOCX(t *testing.T, document string) []byte {
	t.Helper()
	var content bytes.Buffer
	writer := zip.NewWriter(&content)
	part, err := writer.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>`+document+`</w:t></w:r></w:p></w:body></w:document>`); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return content.Bytes()
}

func TestTemplateAPIRestrictsTypesToProtocolAndAppendixA(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)

	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	upload := func(templateType string, payload []byte) (int, []byte) {
		t.Helper()
		var form bytes.Buffer
		writer := multipart.NewWriter(&form)
		if templateType != "" {
			if err := writer.WriteField("template_type", templateType); err != nil {
				t.Fatal(err)
			}
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="file"; filename="template.docx"`)
		header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		file, createErr := writer.CreatePart(header)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := file.Write(payload); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/templates", &form)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		resp, err := client.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		responseBody, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, responseBody
	}

	for _, item := range []struct {
		templateType string
		wantType     string
	}{
		{templateType: "", wantType: "protocol"},
		{templateType: "protocol", wantType: "protocol"},
		{templateType: "appendix_a", wantType: "appendix_a"},
	} {
		status, body = upload(item.templateType, templateTestDOCX(t, "{{card.title}}"))
		if status != http.StatusCreated {
			t.Fatalf("upload %q: %d %s", item.templateType, status, body)
		}
		result := decodeObject(t, body)
		if result["template_type"] != item.wantType {
			t.Fatalf("upload %q returned type %v, want %q", item.templateType, result["template_type"], item.wantType)
		}
	}

	for _, templateType := range []string{"report", "unknown"} {
		status, body = upload(templateType, templateTestDOCX(t, "{{card.title}}"))
		if status != http.StatusBadRequest {
			t.Fatalf("upload %q: %d %s, want 400", templateType, status, body)
		}
	}

	status, body = upload("protocol", templateTestDOCX(t, "{{card.unknown}}"))
	if status != http.StatusBadRequest || decodeObject(t, body)["code"] != "invalid_template" {
		t.Fatalf("upload with unknown placeholder: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/research-cards/1/documents?template_type=report", map[string]any{})
	if status != http.StatusBadRequest {
		t.Fatalf("generate unsupported type: %d %s, want 400", status, body)
	}

	var adminID int32
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE login = 'admin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	_, err := h.pool.Exec(context.Background(), `
INSERT INTO document_templates (template_type, version_number, file_name, content_type, content, sha256_hash, created_by)
VALUES ('report', 1, 'legacy.docx', $1, $2, $3, $4)`,
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document", []byte("legacy"), strings.Repeat("0", 64), adminID)
	if err != nil {
		t.Fatalf("insert legacy template: %v", err)
	}

	status, _, body = client.request(t, http.MethodGet, "/api/v1/templates", nil)
	if status != http.StatusOK {
		t.Fatalf("list templates: %d %s", status, body)
	}
	items := aiObjects(t, decodeObject(t, body), "items")
	if len(items) != 3 {
		t.Fatalf("listed %d supported templates, want 3: %s", len(items), body)
	}
	for _, item := range items {
		if item["template_type"] != "protocol" && item["template_type"] != "appendix_a" {
			t.Fatalf("listed unsupported template: %s", mustJSON(item))
		}
	}
}
