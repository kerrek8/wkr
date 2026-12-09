package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSVExportRecordsAppliedFilters(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	status, headers, body := client.request(t, http.MethodGet, "/api/v1/research-cards/export.csv?q=%20fish%20&status=draft&date_from=2020-01-01&date_to=2030-01-01", nil)
	if status != http.StatusOK {
		t.Fatalf("export: status=%d body=%s", status, body)
	}
	var actorID int
	var format, query, state, from, to, correlation string
	err := h.pool.QueryRow(context.Background(), `
SELECT actor_user_id, after_json->>'format', after_json->'filters'->>'q',
       after_json->'filters'->>'status', after_json->'filters'->>'date_from',
       after_json->'filters'->>'date_to', request_correlation_id
FROM audit_logs WHERE action='export' AND entity_name='research_cards'
ORDER BY id DESC LIMIT 1`).Scan(&actorID, &format, &query, &state, &from, &to, &correlation)
	if err != nil {
		t.Fatal(err)
	}
	var expectedActorID int
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE login='researcher'`).Scan(&expectedActorID); err != nil {
		t.Fatal(err)
	}
	if actorID != expectedActorID || format != "csv" || query != "fish" || state != "draft" || from != "2020-01-01" || to != "2030-01-01" || correlation != headers.Get("X-Correlation-ID") {
		t.Fatalf("unexpected export audit: actor=%d format=%q q=%q status=%q dates=%q..%q correlation=%q", actorID, format, query, state, from, to, correlation)
	}
}
