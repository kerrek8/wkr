package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGeneratedDocumentDownloadsRequireVisibilityOfEveryCardLink(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	t.Cleanup(server.Close)

	ctx := context.Background()
	var organizationID int32
	if err := h.pool.QueryRow(ctx, `SELECT organization_id FROM departments WHERE name='Лаборатория НИР'`).Scan(&organizationID); err != nil {
		t.Fatal(err)
	}
	var outsideDepartmentID int32
	departmentName := fmt.Sprintf("Document visibility %d", time.Now().UTC().UnixNano())
	if err := h.pool.QueryRow(ctx, `INSERT INTO departments (organization_id, name) VALUES ($1, $2) RETURNING id`, organizationID, departmentName).Scan(&outsideDepartmentID); err != nil {
		t.Fatalf("create outside department: %v", err)
	}
	if _, err := h.pool.Exec(ctx, `
INSERT INTO users (department_id, role_id, full_name, login, password_hash)
SELECT $1, id, 'Outside manager', 'outside_manager', crypt('OutsideManager123!', gen_salt('bf'))
FROM roles WHERE code='lab_manager'`, outsideDepartmentID); err != nil {
		t.Fatalf("create outside manager: %v", err)
	}
	if _, err := h.pool.Exec(ctx, `
INSERT INTO users (department_id, role_id, full_name, login, password_hash)
SELECT d.id, r.id, 'Other researcher', 'other_researcher', crypt('OtherResearcher123!', gen_salt('bf'))
FROM departments d CROSS JOIN roles r
WHERE d.name='Лаборатория НИР' AND r.code='researcher'`); err != nil {
		t.Fatalf("create other researcher: %v", err)
	}

	clients := map[string]*apiClient{
		"owner":                   newAPIClient(t, server.URL),
		"other researcher":        newAPIClient(t, server.URL),
		"same department manager": newAPIClient(t, server.URL),
		"outside manager":         newAPIClient(t, server.URL),
		"admin":                   newAPIClient(t, server.URL),
	}
	credentials := map[string][2]string{
		"owner":                   {"researcher", "Researcher123!"},
		"other researcher":        {"other_researcher", "OtherResearcher123!"},
		"same department manager": {"manager", "Manager123!"},
		"outside manager":         {"outside_manager", "OutsideManager123!"},
		"admin":                   {"admin", "ChangeMe123!"},
	}
	for name, client := range clients {
		login, password := credentials[name][0], credentials[name][1]
		status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": login, "password": password})
		if status != http.StatusOK {
			t.Fatalf("login %s: %d %s", name, status, body)
		}
	}

	status, _, body := clients["owner"].request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries: %d %s", status, body)
	}
	dictionaries := decodeObject(t, body)
	typeID := firstDictionaryID(t, dictionaries, "research_types")
	waterBodyID := firstDictionaryID(t, dictionaries, "water_bodies")
	createCard := func(client *apiClient, title string) int {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{"research_type_id": typeID, "water_body_id": waterBodyID, "title": title})
		if status != http.StatusOK {
			t.Fatalf("create card: %d %s", status, body)
		}
		return responseID(t, body)
	}
	ownerCardID := createCard(clients["owner"], "Document visibility owner card")
	otherCardID := createCard(clients["other researcher"], "Document visibility other card")

	var adminID int32
	if err := h.pool.QueryRow(ctx, `SELECT id FROM users WHERE login='admin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	const docxContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	var templateID int32
	if err := h.pool.QueryRow(ctx, `
INSERT INTO document_templates (template_type, version_number, file_name, content_type, content, sha256_hash, created_by)
VALUES ('protocol', 1, 'visibility.docx', $1, $2, $3, $4) RETURNING id`,
		docxContentType, []byte("test template"), strings.Repeat("a", 64), adminID).Scan(&templateID); err != nil {
		t.Fatalf("create template: %v", err)
	}
	insertDocument := func(number string, primaryCardID int, cardIDs []int, metadata any) int64 {
		t.Helper()
		encoded, err := json.Marshal(metadata)
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		err = h.pool.QueryRow(ctx, `
INSERT INTO generated_documents (research_card_id, template_id, document_number, document_date, content_type, content, sha256_hash, generated_by, generation_metadata)
VALUES ($1, $2, $3, CURRENT_DATE, $4, $5, $6, $7, $8::jsonb) RETURNING id`,
			primaryCardID, templateID, number, docxContentType, []byte("test document"), strings.Repeat("b", 64), adminID, string(encoded)).Scan(&id)
		if err != nil {
			t.Fatalf("insert document %s: %v", number, err)
		}
		for position, cardID := range cardIDs {
			if _, err := h.pool.Exec(ctx, `
INSERT INTO generated_document_cards (generated_document_id, research_card_id, position)
VALUES ($1, $2, $3)`, id, cardID, position+1); err != nil {
				t.Fatalf("link document %s to card %d: %v", number, cardID, err)
			}
		}
		return id
	}
	legacyDocumentID := insertDocument("DOC-visibility-single", ownerCardID, []int{ownerCardID}, map[string]any{"template_type": "protocol", "card_id": ownerCardID})
	multiDocumentID := insertDocument("DOC-visibility-multi", ownerCardID, []int{ownerCardID, otherCardID}, map[string]any{"template_type": "appendix_a", "card_ids": []int{ownerCardID, otherCardID}})

	assertDownload := func(t *testing.T, client *apiClient, documentID int64, wantStatus int) {
		t.Helper()
		status, headers, body := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/documents/%d", documentID), nil)
		if status != wantStatus {
			t.Fatalf("download document %d: status=%d body=%s, want %d", documentID, status, body, wantStatus)
		}
		if wantStatus == http.StatusOK && (string(body) != "test document" || !strings.Contains(headers.Get("Content-Disposition"), "DOC-visibility")) {
			t.Fatalf("download response headers=%v body=%q", headers, body)
		}
		if wantStatus == http.StatusNotFound && decodeObject(t, body)["code"] != "not_found" {
			t.Fatalf("denied download did not use not_found: %s", body)
		}
	}

	for _, tc := range []struct {
		name       string
		client     *apiClient
		wantSingle int
		wantMulti  int
	}{
		{name: "owner", client: clients["owner"], wantSingle: http.StatusOK, wantMulti: http.StatusNotFound},
		{name: "other researcher", client: clients["other researcher"], wantSingle: http.StatusNotFound, wantMulti: http.StatusNotFound},
		{name: "same department manager", client: clients["same department manager"], wantSingle: http.StatusOK, wantMulti: http.StatusOK},
		{name: "outside manager", client: clients["outside manager"], wantSingle: http.StatusNotFound, wantMulti: http.StatusNotFound},
		{name: "admin", client: clients["admin"], wantSingle: http.StatusOK, wantMulti: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertDownload(t, tc.client, legacyDocumentID, tc.wantSingle)
			assertDownload(t, tc.client, multiDocumentID, tc.wantMulti)
		})
	}

	for name, path := range map[string]string{
		"single-card": fmt.Sprintf("/api/v1/research-cards/%d/documents?template_type=protocol", otherCardID),
		"multi-card":  "/api/v1/documents",
	} {
		payload := map[string]any{}
		if name == "multi-card" {
			payload = map[string]any{"card_ids": []int{ownerCardID, otherCardID}, "template_type": "appendix_a"}
		}
		status, _, body := clients["owner"].request(t, http.MethodPost, path, payload)
		if status != http.StatusNotFound || decodeObject(t, body)["download_url"] != nil {
			t.Fatalf("unauthorized %s generation returned status=%d body=%s", name, status, body)
		}
	}
}
