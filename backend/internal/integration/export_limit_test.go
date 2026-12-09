package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSVExportRejectsMoreThanLimit(t *testing.T) {
	h := newIntegrationHarness(t)
	ctx := context.Background()
	_, err := h.pool.Exec(ctx, `
INSERT INTO research_cards (card_number, research_type_id, water_body_id, status_id, created_by, title)
SELECT 'LIMIT-' || n, (SELECT id FROM research_types LIMIT 1), (SELECT id FROM water_bodies LIMIT 1),
       (SELECT id FROM card_statuses WHERE code='draft'), (SELECT id FROM users WHERE login='researcher'), 'Limit test'
FROM generate_series(1, 10000) AS n`)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	status, _, body := client.request(t, http.MethodGet, "/api/v1/research-cards/export.csv", nil)
	if status != http.StatusOK || !strings.Contains(string(body), "LIMIT-10000") {
		t.Fatalf("export at limit: status=%d", status)
	}
	status, _, body = client.request(t, http.MethodGet, "/api/v1/research-cards/export.xlsx", nil)
	if status != http.StatusOK || len(body) == 0 {
		t.Fatalf("XLSX at limit: status=%d", status)
	}
	_, err = h.pool.Exec(ctx, `
INSERT INTO research_cards (card_number, research_type_id, water_body_id, status_id, created_by, title)
SELECT 'LIMIT-10001', research_type_id, water_body_id, status_id, created_by, title
FROM research_cards WHERE card_number='LIMIT-1'`)
	if err != nil {
		t.Fatal(err)
	}
	status, headers, body := client.request(t, http.MethodGet, "/api/v1/research-cards/export.csv", nil)
	if status != http.StatusRequestEntityTooLarge || !strings.Contains(string(body), "export_too_large") || !strings.HasPrefix(headers.Get("Content-Type"), "application/json") {
		t.Fatalf("export above limit: status=%d body=%s", status, body)
	}
	status, headers, body = client.request(t, http.MethodGet, "/api/v1/research-cards/export.xlsx", nil)
	if status != http.StatusRequestEntityTooLarge || !strings.Contains(string(body), "export_too_large") || !strings.HasPrefix(headers.Get("Content-Type"), "application/json") {
		t.Fatalf("XLSX above limit: status=%d body=%s", status, body)
	}
	status, _, body = client.request(t, http.MethodGet, "/api/v1/research-cards/export.csv?q=LIMIT-10001", nil)
	if status != http.StatusOK || !strings.Contains(string(body), "LIMIT-10001") {
		t.Fatalf("filtered export: status=%d body=%s", status, body)
	}
}
