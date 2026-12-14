package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectImportPersistsProtocolMethodsSamplesAndFindings(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	var document bytes.Buffer
	archive := zip.NewWriter(&document)
	part, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	const xml = `<w:document xmlns:w="urn:w"><w:body>
<w:p><w:r><w:t>Structured import test</w:t></w:r></w:p>
<w:p><w:r><w:t>Методы: Method Alpha; Method Beta</w:t></w:r></w:p>
<w:tbl>
<w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>Species One</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>5</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Parasite One</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>Species Two</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>6</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Parasite Two</w:t></w:r></w:p></w:tc></w:tr>
</w:tbl></w:body></w:document>`
	if _, err = io.WriteString(part, xml); err != nil {
		t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}

	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)
	if err = writer.WriteField("mode", "direct_write"); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("files", "structured.docx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(document.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &requestBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := client.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	responseBody, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); closeErr != nil {
		t.Errorf("close import response: %v", closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("import: %d %s", response.StatusCode, responseBody)
	}
	result := decodeObject(t, responseBody)
	if result["created"] != float64(1) || result["error"] != float64(0) {
		var message string
		err = h.pool.QueryRow(context.Background(), `SELECT message FROM import_errors ORDER BY id DESC LIMIT 1`).Scan(&message)
		if err != nil {
			t.Fatalf("summary: %s; read import error: %v", responseBody, err)
		}
		t.Fatalf("summary: %s; import error: %s", responseBody, message)
	}

	var samples, findings, methods int
	if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples`).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM parasitology_findings`).Scan(&findings); err != nil {
		t.Fatal(err)
	}
	if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_card_methods`).Scan(&methods); err != nil {
		t.Fatal(err)
	}
	if samples != 2 || findings != 2 || methods != 2 {
		t.Fatalf("persisted samples=%d findings=%d methods=%d, want 2 each", samples, findings, methods)
	}
	var inactive int
	if err = h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_methods WHERE name IN ('Method Alpha', 'Method Beta') AND is_active = false`).Scan(&inactive); err != nil {
		t.Fatal(err)
	}
	if inactive != 2 {
		t.Fatalf("new methods left inactive=%d, want 2", inactive)
	}
}
