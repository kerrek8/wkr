package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/httpapi"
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
		case file["file_name"] == "invalid-date.docx" && aiObjects(t, file, "errors")[0]["code"] != "validation_error":
			t.Fatalf("date validation: %s", mustJSON(file))
		case aiObjects(t, file, "errors")[0]["code"] != "validation_error":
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
func TestImportModesShareValidationReport(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	var doc bytes.Buffer
	zipper := zip.NewWriter(&doc)
	part, err := zipper.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>Fish species: cod</w:t></w:r></w:p><w:p><w:r><w:t>Examined count: many</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид паразита</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
	if err != nil {
		t.Fatal(err)
	}
	if err = zipper.Close(); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"validate_only", "direct_write"} {
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", mode); err != nil {
			t.Fatal(err)
		}
		file, createErr := writer.CreateFormFile("files", "invalid.docx")
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := file.Write(doc.Bytes()); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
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
			t.Fatalf("%s import: %d %s", mode, resp.StatusCode, body)
		}
		batchResult := decodeObject(t, body)
		if batchResult["error"] != float64(1) {
			t.Fatalf("%s summary: %s", mode, body)
		}
		status, _, body = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", responseID(t, body)), nil)
		if status != http.StatusOK {
			t.Fatalf("%s report: %d %s", mode, status, body)
		}
		files := aiObjects(t, decodeObject(t, body), "files")
		if len(files) != 1 || files[0]["status"] != "error" {
			t.Fatalf("%s file report: %s", mode, body)
		}
		result, ok := files[0]["result"].(map[string]any)
		validated, validatedOK := result["validated"].(bool)
		if !ok || !validatedOK || validated || result["cards"] == nil || result["issues"] == nil || result["candidates"] == nil {
			t.Fatalf("%s structured result: %s", mode, mustJSON(files[0]))
		}
		errors := aiObjects(t, files[0], "errors")
		if len(errors) != 1 || errors[0]["code"] != "validation_error" {
			t.Fatalf("%s errors: %s", mode, mustJSON(files[0]))
		}
	}

	var cards, samples int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples`).Scan(&samples); err != nil {
		t.Fatal(err)
	}
	if cards != 0 || samples != 0 {
		t.Fatalf("validation wrote partial data: %d cards, %d samples", cards, samples)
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

	document := func(title string) []byte {
		var doc bytes.Buffer
		docWriter := zip.NewWriter(&doc)
		part, err := docWriter.Create("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		xml := `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>` + title + `</w:t></w:r></w:p><w:p><w:r><w:t>Research type: Imported research</w:t></w:r></w:p><w:p><w:r><w:t>Water body: Unlisted lake</w:t></w:r></w:p><w:p><w:r><w:t>Fish species: Unlisted fish</w:t></w:r></w:p><w:p><w:r><w:t>Examined count: 2</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Показатели</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`
		if _, err := io.WriteString(part, xml); err != nil {
			t.Fatal(err)
		}
		if err := docWriter.Close(); err != nil {
			t.Fatal(err)
		}
		return doc.Bytes()
	}

	importDocument := func(name, mode string, content []byte) map[string]any {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", mode); err != nil {
			t.Fatal(err)
		}
		file, createErr := writer.CreateFormFile("files", name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := file.Write(content); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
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

	preview := importDocument("unknown-references-preview.docx", "validate_only", document("Card title preview"))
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
	for index, name := range []string{"unknown-references-1.docx", "unknown-references-2.docx"} {
		result := importDocument(name, "direct_write", document(fmt.Sprintf("Card title %d", index+1)))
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
	if !fishActive || fishGroup != "Не определена" || !researchTypeActive || !waterBodyActive || district != "Не указан" || basinCode != "import-unassigned" {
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
	_, err = io.WriteString(part, `<w:document xmlns:w="urn:w"><w:body><w:p><w:r><w:t>`+longTitle+`</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>№ п/п</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Вид (форма) рыбы</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Возраст</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Количество исследованных рыб</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты в мышцах</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Паразиты</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Свинец мг/кг</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Imported test fish</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>2</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>4</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>нет</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>нет данных</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>&lt;0,1</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`)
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

	var sampleCount int
	var musclesAbsent bool
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*), bool_or(parasites_in_muscles_absent) FROM fish_samples`).Scan(&sampleCount, &musclesAbsent); err != nil {
		t.Fatal(err)
	}
	if sampleCount != 1 || !musclesAbsent {
		t.Fatalf("imported sample count=%d, parasites_in_muscles_absent=%t", sampleCount, musclesAbsent)
	}
	var qualifier, raw string
	var value float64
	if err := h.pool.QueryRow(context.Background(), `SELECT value_qualifier, numeric_value::float8, raw_display_value FROM indicator_measurements`).Scan(&qualifier, &value, &raw); err != nil {
		t.Fatal(err)
	}
	if qualifier != "less_than" || value != 0.1 || raw != "<0,1" {
		t.Fatalf("imported measurement qualifier=%q value=%v raw=%q", qualifier, value, raw)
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
			if file["status"] != "validated" {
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
func TestImportReportsIncludeNER(t *testing.T) {
	h := newIntegrationHarness(t)
	baseDOCX := integrationDOCX(t)
	wantFiles := map[string][]byte{
		"validate.docx":    baseDOCX,
		"direct.docx":      baseDOCX,
		"unavailable.docx": integrationDOCXWithTitle(t, "Unavailable evidence from integration research."),
		"invalid.docx":     []byte("not a DOCX"),
	}
	calls := 0
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		importFileID, err := strconv.ParseInt(r.FormValue("import_file_id"), 10, 64)
		if err != nil || importFileID <= 0 {
			t.Errorf("AI request import_file_id = %q, err=%v", r.FormValue("import_file_id"), err)
			http.Error(w, "bad file id", http.StatusBadRequest)
			return
		}
		hash := r.FormValue("sha256")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("AI request file: %v", err)
			http.Error(w, "missing file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		content, err := io.ReadAll(file)
		if err != nil {
			t.Errorf("read AI request file: %v", err)
			http.Error(w, "bad file", http.StatusBadRequest)
			return
		}
		wantContent, ok := wantFiles[header.Filename]
		if !ok || !bytes.Equal(content, wantContent) {
			t.Errorf("AI request file %q does not match uploaded DOCX", header.Filename)
		}
		sum := sha256.Sum256(content)
		wantHash := hex.EncodeToString(sum[:])
		if hash != wantHash {
			t.Errorf("AI request hash = %q, want %q", hash, wantHash)
		}
		var persisted bool
		if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM import_files WHERE id = $1)`, importFileID).Scan(&persisted); err != nil || !persisted {
			t.Errorf("processing import file %d is not committed before NER: persisted=%t err=%v", importFileID, persisted, err)
			http.Error(w, "file is not committed", http.StatusInternalServerError)
			return
		}
		if header.Filename == "unavailable.docx" {
			http.Error(w, "NER unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "succeeded", "pipeline_version": "import-entity-ner-v1",
			"model": "integration-model", "ner_model": "integration-ner",
			"file_name": header.Filename, "mime_type": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			"sha256": hash, "import_file_id": importFileID,
			"entities": []map[string]any{{"type": "ORG", "value": "VNIRO", "normalized_value": "VNIRO", "start": 0, "end": 5}},
			"warnings": []string{},
			"provenance": map[string]any{
				"import_file_id": importFileID, "sha256": hash, "file_name": header.Filename,
				"mime_type":   "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
				"chunk_count": 1, "entity_count": 1,
			},
		})
	}))
	defer aiServer.Close()

	cfg := config.Config{AIURL: aiServer.URL, SessionTTL: 2 * time.Hour}
	server := httptest.NewServer(httpapi.NewHandler(h.pool, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	upload := func(mode, name string, content []byte) int {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if mode != "" {
			if err := writer.WriteField("mode", mode); err != nil {
				t.Fatal(err)
			}
		}
		part, err := writer.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(content); err != nil {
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
		responseBody, readErr := io.ReadAll(resp.Body)
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close import response: %v", closeErr)
		}
		if readErr != nil || resp.StatusCode != http.StatusAccepted {
			t.Fatalf("import %q: %v %d %s", name, readErr, resp.StatusCode, responseBody)
		}
		return responseID(t, responseBody)
	}
	report := func(batchID int, name string) map[string]any {
		t.Helper()
		status, _, body := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", batchID), nil)
		if status != http.StatusOK {
			t.Fatalf("report: %d %s", status, body)
		}
		for _, file := range aiObjects(t, decodeObject(t, body), "files") {
			if file["file_name"] == name {
				result, ok := file["result"].(map[string]any)
				if !ok {
					t.Fatalf("file result is not an object: %s", mustJSON(file))
				}
				return result
			}
		}
		t.Fatalf("file %q absent from import report: %s", name, body)
		return nil
	}

	validateBatch := upload("validate_only", "validate.docx", wantFiles["validate.docx"])
	if extraction, ok := report(validateBatch, "validate.docx")["entity_extraction"].(map[string]any); !ok || extraction["status"] != "succeeded" || len(aiObjects(t, extraction, "entities")) != 1 {
		t.Fatalf("validate-only report lacks NER result: %s", mustJSON(extraction))
	}
	directBatch := upload("direct_write", "direct.docx", wantFiles["direct.docx"])
	if extraction, ok := report(directBatch, "direct.docx")["entity_extraction"].(map[string]any); !ok || extraction["status"] != "succeeded" || len(aiObjects(t, extraction, "entities")) != 1 {
		t.Fatalf("direct-write report lacks NER result: %s", mustJSON(extraction))
	}
	unavailableBatch := upload("direct_write", "unavailable.docx", wantFiles["unavailable.docx"])
	unavailableResult := report(unavailableBatch, "unavailable.docx")
	if _, ok := unavailableResult["card_id"]; !ok {
		t.Fatalf("direct-write result omitted the created card after NER failure: %s", mustJSON(unavailableResult))
	}
	if extraction, ok := unavailableResult["entity_extraction"].(map[string]any); !ok || extraction["status"] != "unavailable" || extraction["warning"] != "entity_extraction_unavailable" {
		t.Fatalf("NER failure is not reported as a safe advisory warning: %s", mustJSON(extraction))
	}
	callsBeforeInvalid := calls
	invalidBatch := upload("validate_only", "invalid.docx", wantFiles["invalid.docx"])
	invalidResult := report(invalidBatch, "invalid.docx")
	if calls != callsBeforeInvalid || invalidResult["entity_extraction"] != nil {
		t.Fatalf("NER was called for invalid local parse: calls before=%d after=%d, result=%s", callsBeforeInvalid, calls, mustJSON(invalidResult))
	}
}
func TestDirectImportDeduplicatesAcrossBatchesButAllowsValidation(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	doc := integrationDOCX(t)
	upload := func(mode string) map[string]any {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", mode); err != nil {
			t.Fatal(err)
		}
		file, createErr := writer.CreateFormFile("files", "same.docx")
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := file.Write(doc); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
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
		if err != nil || resp.StatusCode != http.StatusAccepted {
			t.Fatalf("%s import: %v %d %s", mode, err, resp.StatusCode, body)
		}
		return decodeObject(t, body)
	}

	preview := upload("validate_only")
	if preview["validated"] != float64(1) || preview["skipped"] != float64(0) {
		t.Fatalf("validation-only upload was not retained for preview: %s", mustJSON(preview))
	}
	previewID, ok := preview["id"].(float64)
	if !ok {
		t.Fatalf("validation response omitted batch ID: %s", mustJSON(preview))
	}
	reportStatus, _, previewReport := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", int(previewID)), nil)
	if reportStatus != http.StatusOK {
		t.Fatalf("validation report: %d %s", reportStatus, previewReport)
	}
	previewFiles := aiObjects(t, decodeObject(t, previewReport), "files")
	if len(previewFiles) != 1 || previewFiles[0]["status"] != "validated" {
		t.Fatalf("validation report has wrong file status: %s", previewReport)
	}
	firstWrite := upload("direct_write")
	if firstWrite["created"] != float64(1) || firstWrite["skipped"] != float64(0) {
		t.Fatalf("direct write after preview was blocked: %s", mustJSON(firstWrite))
	}
	repeatedWrite := upload("direct_write")
	if repeatedWrite["created"] != float64(0) || repeatedWrite["skipped"] != float64(1) {
		t.Fatalf("repeated direct write was not skipped: %s", mustJSON(repeatedWrite))
	}
	repeatedPreview := upload("validate_only")
	if repeatedPreview["validated"] != float64(1) || repeatedPreview["skipped"] != float64(0) {
		t.Fatalf("validation-only preview of an imported file was blocked: %s", mustJSON(repeatedPreview))
	}

	var cards int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if cards != 1 {
		t.Fatalf("duplicate file created %d cards, want 1", cards)
	}
}

func TestConcurrentDirectImportsCreateOnlyOneCard(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	doc := integrationDOCX(t)
	requests := make([]*http.Request, 2)
	for index := range requests {
		var requestErr error
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", "direct_write"); err != nil {
			t.Fatal(err)
		}
		file, createErr := writer.CreateFormFile("files", fmt.Sprintf("same-%d.docx", index))
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := file.Write(doc); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := writer.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		requests[index], requestErr = http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		requests[index].Header.Set("Content-Type", writer.FormDataContentType())
	}

	type response struct {
		status int
		body   []byte
		err    error
	}
	start := make(chan struct{})
	results := make(chan response, len(requests))
	for _, req := range requests {
		go func(req *http.Request) {
			<-start
			resp, err := client.client.Do(req)
			if err != nil {
				results <- response{err: err}
				return
			}
			body, err := io.ReadAll(resp.Body)
			if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
				err = closeErr
			}
			results <- response{status: resp.StatusCode, body: body, err: err}
		}(req)
	}
	close(start)

	created, skipped := 0, 0
	for range requests {
		result := <-results
		if result.err != nil || result.status != http.StatusAccepted {
			t.Fatalf("concurrent import: %v %d %s", result.err, result.status, result.body)
		}
		summary := decodeObject(t, result.body)
		createdValue, ok := summary["created"].(float64)
		if !ok {
			t.Fatalf("concurrent import summary omitted created: %s", result.body)
		}
		skippedValue, ok := summary["skipped"].(float64)
		if !ok {
			t.Fatalf("concurrent import summary omitted skipped: %s", result.body)
		}
		created += int(createdValue)
		skipped += int(skippedValue)
	}
	if created != 1 || skipped != 1 {
		t.Fatalf("concurrent duplicate summaries: created=%d skipped=%d, want 1 each", created, skipped)
	}

	var cards int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
		t.Fatal(err)
	}
	if cards != 1 {
		t.Fatalf("concurrent duplicate file created %d cards, want 1", cards)
	}
}

func TestImportSkipsDuplicateContentWithinBatch(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}
	doc := integrationDOCX(t)
	uploadPair := func(mode string) map[string]any {
		t.Helper()
		var batch bytes.Buffer
		writer := multipart.NewWriter(&batch)
		if err := writer.WriteField("mode", mode); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"first.docx", "duplicate.docx"} {
			file, err := writer.CreateFormFile("files", name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(doc); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/api/v1/imports", &batch)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", writer.FormDataContentType())
		response, err := client.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("close import response: %v", closeErr)
			}
		}()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != http.StatusAccepted {
			t.Fatalf("%s import: %v %d %s", mode, err, response.StatusCode, body)
		}
		return decodeObject(t, body)
	}

	for _, mode := range []string{"validate_only", "direct_write"} {
		summary := uploadPair(mode)
		wantStatus, countKey := "validated", "validated"
		if mode == "direct_write" {
			wantStatus, countKey = "created", "created"
		}
		if summary[countKey] != float64(1) || summary["skipped"] != float64(1) || summary["error"] != float64(0) {
			t.Fatalf("%s duplicate summary: %s", mode, mustJSON(summary))
		}
		batchID, ok := summary["id"].(float64)
		if !ok {
			t.Fatalf("%s duplicate summary omitted batch ID: %s", mode, mustJSON(summary))
		}
		reportStatus, _, reportBody := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/imports/%d", int(batchID)), nil)
		if reportStatus != http.StatusOK {
			t.Fatalf("%s duplicate report: %d %s", mode, reportStatus, reportBody)
		}
		files := aiObjects(t, decodeObject(t, reportBody), "files")
		if len(files) != 2 || files[0]["file_name"] != "first.docx" || files[0]["status"] != wantStatus ||
			files[1]["file_name"] != "duplicate.docx" || files[1]["status"] != "skipped" {
			t.Fatalf("%s duplicate file order/status: %s", mode, reportBody)
		}
		if files[0]["sha256_hash"] != files[1]["sha256_hash"] || files[0]["file_size_bytes"] != files[1]["file_size_bytes"] {
			t.Fatalf("%s duplicate file metadata differs: %s", mode, reportBody)
		}
		var cards, samples int
		if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM research_cards`).Scan(&cards); err != nil {
			t.Fatal(err)
		}
		if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM fish_samples`).Scan(&samples); err != nil {
			t.Fatal(err)
		}
		if mode == "validate_only" && (cards != 0 || samples != 0) {
			t.Fatalf("validate-only duplicate wrote %d cards and %d samples", cards, samples)
		}
		if mode == "direct_write" && cards != 1 {
			t.Fatalf("duplicate direct write created %d cards, want 1", cards)
		}
	}
}
