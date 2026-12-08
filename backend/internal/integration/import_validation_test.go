package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectImportRejectsInvalidSampleWithoutPartialCard(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}
	var species string
	if err := h.pool.QueryRow(context.Background(), `SELECT code FROM fish_species ORDER BY id LIMIT 1`).Scan(&species); err != nil {
		t.Fatal(err)
	}
	var batch bytes.Buffer
	writer := multipart.NewWriter(&batch)
	if err := writer.WriteField("mode", "direct_write"); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ name, species, count string }{
		{"unknown.docx", "unknown-species", "2"},
		{"nonnumeric.docx", species, "many"},
		{"overflow.docx", species, "2147483648"},
		{"valid.docx", species, "2"},
	} {
		var doc bytes.Buffer
		zipper := zip.NewWriter(&doc)
		part, err := zipper.Create("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintf(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>Fish species: %s</w:t></w:r></w:p><w:p><w:r><w:t>Examined count: %s</w:t></w:r></w:p></w:body></w:document>`, item.species, item.count)
		if err != nil {
			t.Fatal(err)
		}
		if err := zipper.Close(); err != nil {
			t.Fatal(err)
		}
		file, err := writer.CreateFormFile("files", item.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(doc.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/imports", &batch)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("import: %d %s", resp.StatusCode, body)
	}
	result := decodeObject(t, body)
	if result["created"] != float64(1) || result["error"] != float64(3) {
		t.Fatalf("summary: %s", body)
	}
	status, _, body = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", responseID(t, body)), nil)
	if status != http.StatusOK {
		t.Fatalf("report: %d %s", status, body)
	}
	files := aiObjects(t, decodeObject(t, body), "files")
	if len(files) != 4 {
		t.Fatalf("report: %s", body)
	}
	for _, file := range files {
		if file["file_name"] == "valid.docx" {
			if file["status"] != "created" {
				t.Fatalf("valid file: %s", mustJSON(file))
			}
		} else if file["status"] != "error" || len(aiObjects(t, file, "errors")) != 1 || aiObjects(t, file, "errors")[0]["code"] != "validation_error" {
			t.Fatalf("invalid file: %s", mustJSON(file))
		}
	}
	var cards, samples int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples`).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if cards != 1 || samples != 1 {
		t.Fatalf("partial writes: %d cards, %d samples", cards, samples)
	}
}
