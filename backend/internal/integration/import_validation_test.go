package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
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
	for _, item := range []struct{ name, species, count, date string }{
		{"unknown.docx", "unknown-species", "2", ""},
		{"nonnumeric.docx", species, "many", ""},
		{"overflow.docx", species, "2147483648", ""},
		{"invalid-date.docx", species, "2", "not-a-date"},
		{"valid.docx", species, "2", ""},
	} {
		var doc bytes.Buffer
		zipper := zip.NewWriter(&doc)
		part, err := zipper.Create("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintf(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>Fish species: %s</w:t></w:r></w:p><w:p><w:r><w:t>Examined count: %s</w:t></w:r></w:p><w:p><w:r><w:t>Catch date start: %s</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`, item.species, item.count, item.date)
		if err != nil {
			t.Fatal(err)
		}
		if err = zipper.Close(); err != nil {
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
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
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
	if result["created"] != float64(2) || result["error"] != float64(3) {
		t.Fatalf("summary: %s", body)
	}
	status, _, body = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", responseID(t, body)), nil)
	if status != http.StatusOK {
		t.Fatalf("report: %d %s", status, body)
	}
	files := aiObjects(t, decodeObject(t, body), "files")
	if len(files) != 5 {
		t.Fatalf("report: %s", body)
	}
	for _, file := range files {
		switch {
		case file["file_name"] == "unknown.docx" || file["file_name"] == "valid.docx":
			if file["status"] != "created" {
				t.Fatalf("created file: %s", mustJSON(file))
			}
		case file["status"] != "error" || len(aiObjects(t, file, "errors")) != 1:
			t.Fatalf("invalid file: %s", mustJSON(file))
		case file["file_name"] == "invalid-date.docx" && aiObjects(t, file, "errors")[0]["code"] != "import_error":
			t.Fatalf("write failure: %s", mustJSON(file))
		case file["file_name"] != "invalid-date.docx" && aiObjects(t, file, "errors")[0]["code"] != "validation_error":
			t.Fatalf("validation failure: %s", mustJSON(file))
		}
	}
	var cards, samples int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples`).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if cards != 2 || samples != 2 {
		t.Fatalf("partial writes: %d cards, %d samples", cards, samples)
	}
}
func TestDirectImportCreatesUnknownReferences(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	var doc bytes.Buffer
	docWriter := zip.NewWriter(&doc)
	part, err := docWriter.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>Card title</w:t></w:r></w:p><w:p><w:r><w:t>Research type: Imported research</w:t></w:r></w:p><w:p><w:r><w:t>Water body: Unlisted lake</w:t></w:r></w:p><w:p><w:r><w:t>Fish species: Unlisted fish</w:t></w:r></w:p><w:p><w:r><w:t>Examined count: 2</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Показатели</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if err != nil {
		t.Fatal(err)
	}
	if err = docWriter.Close(); err != nil {
		t.Fatal(err)
	}

	importDocument := func(name, mode string) map[string]any {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", mode); err != nil {
			t.Fatal(err)
		}
		file, err := writer.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(doc.Bytes()); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		resp, err := client.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close import response: %v", closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("import: %d %s", resp.StatusCode, body)
		}
		return decodeObject(t, body)
	}

	preview := importDocument("unknown-references-preview.docx", "validate_only")
	if preview["validated"] != float64(1) || preview["created"] != float64(0) || preview["error"] != float64(0) {
		t.Fatalf("validation-only summary: %s", mustJSON(preview))
	}
	var previewReferences int
	if err := h.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM fish_species WHERE common_name = 'Unlisted fish') + (SELECT count(*) FROM research_types WHERE name = 'Imported research') + (SELECT count(*) FROM water_bodies WHERE name = 'Unlisted lake')`).Scan(&previewReferences); err != nil {
		t.Fatal(err)
	}
	if previewReferences != 0 {
		t.Fatalf("validate-only created %d references", previewReferences)
	}
	for _, name := range []string{"unknown-references-1.docx", "unknown-references-2.docx"} {
		result := importDocument(name, "direct_write")
		if result["created"] != float64(1) || result["error"] != float64(0) {
			t.Fatalf("import summary: %s", mustJSON(result))
		}
	}

	var fishID, researchTypeID, waterBodyID int32
	var fishActive, researchTypeActive, waterBodyActive bool
	var fishGroup, basinCode, district string
	if err := h.pool.QueryRow(context.Background(), `SELECT id, is_active, ecological_group FROM fish_species WHERE common_name = 'Unlisted fish'`).Scan(&fishID, &fishActive, &fishGroup); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT id, is_active FROM research_types WHERE name = 'Imported research'`).Scan(&researchTypeID, &researchTypeActive); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT wb.id, wb.is_active, wb.district, b.code FROM water_bodies wb JOIN water_basins b ON b.id = wb.basin_id WHERE wb.name = 'Unlisted lake'`).Scan(&waterBodyID, &waterBodyActive, &district, &basinCode); err != nil {
		t.Fatal(err)
	}
	if fishActive || fishGroup != "Не определена" || researchTypeActive || waterBodyActive || district != "Не указан" || basinCode != "import-unassigned" {
		t.Fatalf("unexpected imported references: fish active=%v group=%q; research type active=%v; water body active=%v district=%q basin=%q", fishActive, fishGroup, researchTypeActive, waterBodyActive, district, basinCode)
	}

	var cardCount, sampleCount int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards WHERE research_type_id = $1 AND water_body_id = $2`, researchTypeID, waterBodyID).Scan(&cardCount); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples WHERE fish_species_id = $1`, fishID).Scan(&sampleCount); err != nil {
		t.Fatal(err)
	}
	if cardCount != 2 || sampleCount != 2 {
		t.Fatalf("imported cards/samples do not reference the created entries: %d cards, %d samples", cardCount, sampleCount)
	}
	var fishReferences, typeReferences, bodyReferences int
	for query, destination := range map[string]*int{
		`SELECT count(*) FROM fish_species WHERE common_name = 'Unlisted fish'`:                                                                        &fishReferences,
		`SELECT count(*) FROM research_types WHERE name = 'Imported research'`:                                                                         &typeReferences,
		`SELECT count(*) FROM water_bodies WHERE basin_id = (SELECT id FROM water_basins WHERE code = 'import-unassigned') AND name = 'Unlisted lake'`: &bodyReferences,
	} {
		if err := h.pool.QueryRow(context.Background(), query).Scan(destination); err != nil {
			t.Fatal(err)
		}
	}
	if fishReferences != 1 || typeReferences != 1 || bodyReferences != 1 {
		t.Fatalf("repeat import created duplicate references: fish=%d research types=%d water bodies=%d", fishReferences, typeReferences, bodyReferences)
	}
}
func TestDirectImportCreatesCardFromLongDOCX(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	var doc bytes.Buffer
	docWriter := zip.NewWriter(&doc)
	part, err := docWriter.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	longTitle := strings.Repeat("ё", 301)
	_, err = io.WriteString(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>`+longTitle+`</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if err != nil {
		t.Fatal(err)
	}
	if err = docWriter.Close(); err != nil {
		t.Fatal(err)
	}

	var batch bytes.Buffer
	writer := multipart.NewWriter(&batch)
	if err = writer.WriteField("mode", "direct_write"); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("files", "long-title.docx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(doc.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Errorf("close import response: %v", closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("import: %d %s", resp.StatusCode, body)
	}
	result := decodeObject(t, body)
	if result["created"] != float64(1) || result["error"] != float64(0) {
		t.Fatalf("summary: %s", body)
	}
	var title string
	if err := h.pool.QueryRow(context.Background(), `SELECT title FROM research_cards`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != strings.Repeat("ё", 300) {
		t.Fatalf("imported title has %d runes, want 300", len([]rune(title)))
	}
}


func TestImportReportsRejectedFiles(t *testing.T) {
	h := newIntegrationHarness(t)
	handler := integrationHandler(h.pool)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}
	var batch bytes.Buffer
	writer := multipart.NewWriter(&batch)
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"empty.docx", nil},
		{"large.docx", bytes.Repeat([]byte{'x'}, 20*1024*1024+1)},
		{"valid.docx", integrationDOCX(t)},
	} {
		part, err := writer.CreateFormFile("files", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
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
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("import: %v %d %s", err, resp.StatusCode, body)
	}
	result := decodeObject(t, body)
	if result["validated"] != float64(1) || result["error"] != float64(2) {
		t.Fatalf("summary: %s", body)
	}
	status, _, body = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", responseID(t, body)), nil)
	if status != http.StatusOK {
		t.Fatalf("report: %d %s", status, body)
	}
	files := aiObjects(t, decodeObject(t, body), "files")
	if len(files) != 3 {
		t.Fatalf("report: %s", body)
	}
	for _, file := range files {
		if file["file_name"] == "valid.docx" {
			if file["status"] != "created" {
				t.Fatalf("valid file: %s", mustJSON(file))
			}
		} else if file["status"] != "error" || len(aiObjects(t, file, "errors")) != 1 || aiObjects(t, file, "errors")[0]["code"] != "invalid_size" || file["sha256_hash"] != "" {
			t.Fatalf("rejected file: %s", mustJSON(file))
		}
	}

	var broken bytes.Buffer
	brokenWriter := multipart.NewWriter(&broken)
	part, err := brokenWriter.CreateFormFile("files", "unreadable.docx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte("unreadable")); err != nil {
		t.Fatal(err)
	}
	if err = brokenWriter.Close(); err != nil {
		t.Fatal(err)
	}
	form, err := multipart.NewReader(&broken, brokenWriter.Boundary()).ReadForm(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := form.RemoveAll(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", http.NoBody)
	req.MultipartForm = form
	for _, cookie := range client.client.Jar.Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("unreadable import: %d %s", recorder.Code, recorder.Body.String())
	}
	status, _, body = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", responseID(t, recorder.Body.Bytes())), nil)
	if status != http.StatusOK {
		t.Fatalf("unreadable report: %d %s", status, body)
	}
	files = aiObjects(t, decodeObject(t, body), "files")
	if len(files) != 1 || files[0]["status"] != "error" || len(aiObjects(t, files[0], "errors")) != 1 || aiObjects(t, files[0], "errors")[0]["code"] != "read_error" {
		t.Fatalf("unreadable file report: %s", body)
	}
}
func TestValidatedImportFilesPreserveBatchHistory(t *testing.T) {
	h := newIntegrationHarness(t)
	ctx := context.Background()

	var userID int32
	if err := h.pool.QueryRow(ctx, `SELECT id FROM users WHERE login = 'admin'`).Scan(&userID); err != nil {
		t.Fatalf("find integration user: %v", err)
	}
	var batchID int64
	if err := h.pool.QueryRow(ctx, `
INSERT INTO import_batches (started_by, mode, status)
VALUES ($1, 'validate_only', 'completed')
RETURNING id`, userID).Scan(&batchID); err != nil {
		t.Fatalf("create import batch: %v", err)
	}
	var fileID int64
	if err := h.pool.QueryRow(ctx, `
INSERT INTO import_files (import_batch_id, file_name, file_size_bytes, sha256_hash, content, status)
VALUES ($1, 'validated.docx', 1, repeat('a', 64), '\x01'::bytea, 'validated')
RETURNING id`, batchID).Scan(&fileID); err != nil {
		t.Fatalf("create validated import file: %v", err)
	}

	var linkedCount int
	if err := h.pool.QueryRow(ctx, `
SELECT count(*)
FROM import_files f
JOIN import_batches b ON b.id = f.import_batch_id
WHERE f.id = $1 AND b.id = $2 AND f.status = 'validated'`, fileID, batchID).Scan(&linkedCount); err != nil {
		t.Fatalf("read import history relation: %v", err)
	}
	if linkedCount != 1 {
		t.Fatalf("expected validated file to retain its batch relation, got %d rows", linkedCount)
	}

	var preservedRelations int
	if err := h.pool.QueryRow(ctx, `
SELECT count(*)
FROM pg_constraint c
JOIN pg_class t ON t.oid = c.conrelid
WHERE c.contype = 'f'
  AND t.relnamespace = current_schema()::regnamespace
  AND c.confdeltype = 'r'
  AND (t.relname, c.conname) IN (
      ('import_files', 'fk_import_files_card'),
      ('generated_documents', 'fk_generated_documents_card')
  )`).Scan(&preservedRelations); err != nil {
		t.Fatalf("read document relation constraints: %v", err)
	}
	if preservedRelations != 2 {
		t.Fatalf("expected import-file and generated-document card relations, got %d", preservedRelations)
	}
	if _, err := h.pool.Exec(ctx, `DELETE FROM import_batches WHERE id = $1`, batchID); err == nil {
		t.Fatal("expected historical import batch deletion to be restricted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23503" {
			t.Fatalf("expected foreign-key restriction, got %v", err)
		}
	}
}
