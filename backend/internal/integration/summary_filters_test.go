package integration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSummariesRespectRegistryFilters(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	researcher := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	manager := loginAIClient(t, server.URL, "manager", "Manager123!")
	admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")

	status, _, body := researcher.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries: %d %s", status, body)
	}
	dict := decodeObject(t, body)
	var waterBodyID, basinID, zoneID int
	if err := h.pool.QueryRow(t.Context(), `SELECT id, basin_id, COALESCE(zone_id, 0) FROM water_bodies WHERE is_active ORDER BY id LIMIT 1`).Scan(&waterBodyID, &basinID, &zoneID); err != nil {
		t.Fatalf("find active water body: %v", err)
	}
	if zoneID == 0 {
		if err := h.pool.QueryRow(t.Context(), `INSERT INTO zones (basin_id, code, name) VALUES ($1, 'summary-parity-zone', 'Summary parity zone') RETURNING id`, basinID).Scan(&zoneID); err != nil {
			t.Fatalf("create summary parity zone: %v", err)
		}
		if _, err := h.pool.Exec(t.Context(), `UPDATE water_bodies SET zone_id=$1 WHERE id=$2`, zoneID, waterBodyID); err != nil {
			t.Fatalf("assign summary parity zone: %v", err)
		}
	}
	fishSpeciesID := firstDictionaryID(t, dict, "fish_species")
	status, _, body = researcher.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": firstDictionaryID(t, dict, "research_types"),
		"water_body_id":    waterBodyID,
		"title":            "Summary filter test",
		"conclusion":       "conclusion parity marker",
	})
	if status != http.StatusOK {
		t.Fatalf("create card: %d %s", status, body)
	}
	cardID := responseID(t, body)
	status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", cardID), map[string]any{
		"fish_species_id": fishSpeciesID,
		"examined_count":  0,
		"note":            "sample note parity marker",
	})
	if status != http.StatusCreated {
		t.Fatalf("create sample: %d %s", status, body)
	}
	var researcherID, departmentID int
	if err := h.pool.QueryRow(t.Context(), `SELECT id, department_id FROM users WHERE login='researcher'`).Scan(&researcherID, &departmentID); err != nil {
		t.Fatalf("find researcher scope: %v", err)
	}

	filters := []struct {
		name   string
		values url.Values
		want   int
	}{
		{"title", url.Values{"q": {"Summary filter test"}}, 1},
		{"conclusion", url.Values{"q": {"conclusion parity marker"}}, 1},
		{"sample note", url.Values{"q": {"sample note parity marker"}}, 1},
		{"status", url.Values{"status": {"draft"}}, 1},
		{"empty result", url.Values{"q": {"absent-value"}}, 0},
		{"status mismatch", url.Values{"status": {"approved"}}, 0},
		{"water body", url.Values{"water_body_id": {fmt.Sprint(waterBodyID)}}, 1},
		{"zone", url.Values{"zone_id": {fmt.Sprint(zoneID)}}, 1},
		{"fish species", url.Values{"fish_species_id": {fmt.Sprint(fishSpeciesID)}}, 1},
		{"department", url.Values{"filter_department_id": {fmt.Sprint(departmentID)}}, 1},
		{"executor", url.Values{"executor_id": {fmt.Sprint(researcherID)}}, 1},
		{"date from", url.Values{"date_from": {"2030-01-01"}}, 0},
		{"date to", url.Values{"date_to": {"2020-01-01"}}, 0},
	}
	for _, caller := range []struct {
		name   string
		client *apiClient
	}{{"researcher", researcher}, {"manager", manager}, {"admin", admin}} {
		for _, filter := range filters {
			t.Run(caller.name+"/"+filter.name, func(t *testing.T) {
				query := filter.values.Encode()
				status, _, body := caller.client.request(t, http.MethodGet, "/api/v1/research-cards/?"+query, nil)
				if status != http.StatusOK {
					t.Fatalf("registry: %d %s", status, body)
				}
				total := aiInt(t, decodeObject(t, body), "total")
				if total != filter.want {
					t.Fatalf("registry total=%d want %d for %s", total, filter.want, query)
				}

				status, _, body = caller.client.request(t, http.MethodGet, "/api/v1/summaries?"+query, nil)
				if status != http.StatusOK {
					t.Fatalf("summaries: %d %s", status, body)
				}
				rows := aiObjects(t, decodeObject(t, body), "cards_by_status")
				summaryTotal := 0
				for _, row := range rows {
					summaryTotal += aiInt(t, row, "count")
				}
				if summaryTotal != total {
					t.Fatalf("summary total=%d does not match registry total=%d for %s: %s", summaryTotal, total, query, body)
				}
			})
		}
	}
}
