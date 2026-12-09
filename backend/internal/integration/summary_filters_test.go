package integration

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSummariesRespectRegistryFilters(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	status, _, body := client.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries: %d %s", status, body)
	}
	dict := decodeObject(t, body)
	status, _, body = client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": firstDictionaryID(t, dict, "research_types"),
		"water_body_id":    firstDictionaryID(t, dict, "water_bodies"),
		"title":            "Summary filter test",
	})
	if status != http.StatusOK {
		t.Fatalf("create card: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodGet, "/api/v1/summaries?q="+url.QueryEscape("Summary filter test")+"&status=draft", nil)
	if status != http.StatusOK {
		t.Fatalf("filtered summaries: %d %s", status, body)
	}
	summaries := aiObjects(t, decodeObject(t, body), "cards_by_status")
	if len(summaries) != 1 || summaries[0]["status"] != "draft" || summaries[0]["count"] != float64(1) {
		t.Fatalf("filtered summaries: %s", body)
	}
	for _, filter := range []string{"q=absent-value", "status=approved", "date_from=2020-01-01", "date_to=2030-01-01"} {
		status, _, body = client.request(t, http.MethodGet, "/api/v1/summaries?"+filter, nil)
		if status != http.StatusOK || len(aiObjects(t, decodeObject(t, body), "cards_by_status")) != 0 {
			t.Fatalf("summary filter %s: status=%d body=%s", filter, status, body)
		}
	}
}
