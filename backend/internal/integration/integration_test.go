package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHTTPScenariosAgainstPostgreSQL(t *testing.T) {
	harness := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(harness.pool))
	t.Cleanup(server.Close)

	researcher := newAPIClient(t, server.URL)
	manager := newAPIClient(t, server.URL)

	t.Run("authentication and dictionaries", func(t *testing.T) {
		status, _, _ := researcher.request(t, http.MethodGet, "/api/v1/me", nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("unauthenticated /me status=%d, want 401", status)
		}

		status, headers, body := researcher.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": "researcher", "password": "Researcher123!"})
		if status != http.StatusOK || len(headers.Values("Set-Cookie")) == 0 {
			t.Fatalf("login status=%d cookies=%v body=%s", status, headers.Values("Set-Cookie"), body)
		}
		meStatus, _, meBody := researcher.request(t, http.MethodGet, "/api/v1/me", nil)
		if meStatus != http.StatusOK || !strings.Contains(string(meBody), `"role":"researcher"`) {
			t.Fatalf("/me status=%d body=%s", meStatus, meBody)
		}

		status, _, body = researcher.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": "researcher", "password": "wrong"})
		if status != http.StatusUnauthorized {
			t.Fatalf("invalid login status=%d body=%s", status, body)
		}

		status, _, body = researcher.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
		if status != http.StatusOK {
			t.Fatalf("dictionaries status=%d body=%s", status, body)
		}
		dictionaries := decodeObject(t, body)
		for _, key := range []string{"research_types", "water_bodies", "fish_species", "indicators", "research_methods", "parasites", "organ_localizations", "sanitary_statuses"} {
			if firstDictionaryID(t, dictionaries, key) < 1 {
				t.Fatalf("dictionary %q did not contain a valid id", key)
			}
		}
	})

	status, _, body := researcher.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries status=%d body=%s", status, body)
	}
	dictionaries := decodeObject(t, body)
	typeID := firstDictionaryID(t, dictionaries, "research_types")
	waterBodyID := firstDictionaryID(t, dictionaries, "water_bodies")
	fishSpeciesID := firstDictionaryID(t, dictionaries, "fish_species")
	indicatorID := firstDictionaryID(t, dictionaries, "indicators")
	methodID := firstDictionaryID(t, dictionaries, "research_methods")
	parasiteID := firstDictionaryID(t, dictionaries, "parasites")
	localizationID := firstDictionaryID(t, dictionaries, "organ_localizations")

	title := fmt.Sprintf("Integration card %d", time.Now().UTC().UnixNano())
	var cardID, sampleID int
	t.Run("card CRUD and scientific records", func(t *testing.T) {
		status, _, body = researcher.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{"research_type_id": typeID, "water_body_id": waterBodyID})
		if status != http.StatusBadRequest {
			t.Fatalf("invalid card status=%d body=%s", status, body)
		}

		status, _, body = researcher.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{"research_type_id": typeID, "water_body_id": waterBodyID, "title": title, "catch_period_text": "spring"})
		if status != http.StatusOK {
			t.Fatalf("create card status=%d body=%s", status, body)
		}
		cardID = responseID(t, body)
		for _, suffix := range []string{"/", "/submit", "/methods", "/samples"} {
			path := fmt.Sprintf("/api/v1/research-cards/%d%s", int64(cardID)+(1<<32), suffix)
			method := http.MethodPost
			if suffix == "/" {
				method = http.MethodGet
			}
			status, _, body = researcher.request(t, method, path, nil)
			if status != http.StatusBadRequest {
				t.Fatalf("overflow card id %s: status=%d body=%s", path, status, body)
			}
		}

		status, _, body = researcher.request(t, http.MethodGet, "/api/v1/research-cards/?q="+url.QueryEscape(title), nil)
		if status != http.StatusOK || !strings.Contains(string(body), title) {
			t.Fatalf("list cards status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), nil)
		if status != http.StatusOK || !strings.Contains(string(body), title) {
			t.Fatalf("get card status=%d body=%s", status, body)
		}

		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", cardID), map[string]any{"method_id": methodID, "note": "integration method"})
		if status != http.StatusCreated {
			t.Fatalf("create method status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", cardID), map[string]any{"fish_species_id": fishSpeciesID, "examined_count": 12, "fish_age": "adult", "note": "integration sample"})
		if status != http.StatusCreated {
			t.Fatalf("create sample status=%d body=%s", status, body)
		}
		sampleID = responseID(t, body)

		for _, ids := range []struct {
			cardID, sampleID int64
			wantStatus       int
		}{
			{int64(cardID) + 1_000_000, int64(sampleID), http.StatusNotFound},
			{int64(cardID), int64(sampleID) + (1 << 32), http.StatusBadRequest},
			{0, int64(sampleID), http.StatusNotFound},
		} {
			path := fmt.Sprintf("/api/v1/research-cards/%d/samples/%d", ids.cardID, ids.sampleID)
			for _, attempt := range []struct {
				method, suffix string
				payload        map[string]any
			}{
				{http.MethodPatch, "", map[string]any{"fish_age": "wrong parent"}},
				{http.MethodPost, "/measurements", map[string]any{"indicator_id": indicatorID, "numeric_value": 1}},
				{http.MethodPost, "/parasitology", map[string]any{"parasite_id": parasiteID}},
			} {
				status, _, body = researcher.request(t, attempt.method, path+attempt.suffix, attempt.payload)
				if status != ids.wantStatus {
					t.Fatalf("sample path %s: status=%d, want %d body=%s", path+attempt.suffix, status, ids.wantStatus, body)
				}
			}
		}

		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples/%d/measurements", cardID, sampleID), map[string]any{"indicator_id": indicatorID, "value_qualifier": "exact", "numeric_value": 4.25, "raw_display_value": "4.25"})
		if status != http.StatusCreated {
			t.Fatalf("create measurement status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples/%d/parasitology", cardID, sampleID), map[string]any{"parasite_id": parasiteID, "localization_id": localizationID, "infected_count": 2, "extensity_percent": 16.67, "intensity_mean": 1.5})
		if status != http.StatusCreated {
			t.Fatalf("create parasitology finding status=%d body=%s", status, body)
		}

		status, _, body = researcher.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), nil)
		if status != http.StatusOK || !strings.Contains(string(body), `"samples":[`) || !strings.Contains(string(body), `"methods":[`) {
			t.Fatalf("card details status=%d body=%s", status, body)
		}
		samples := aiObjects(t, decodeObject(t, body), "samples")
		measurements := aiObjects(t, samples[0], "measurements")
		indicators := aiObjects(t, dictionaries, "indicators")
		findings := aiObjects(t, samples[0], "parasitology_findings")
		if samples[0]["fish_age"] != "adult" || len(findings) != 1 {
			t.Fatalf("rejected sample mutations changed data: %s", body)
		}
		if len(measurements) != 1 || measurements[0]["indicator"] != indicators[0]["name"] {
			t.Fatalf("measurement indicator missing: %s", body)
		}
		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples/%d/measurements", cardID, sampleID), map[string]any{"indicator_id": indicatorID})
		if status != http.StatusBadRequest {
			t.Fatalf("invalid measurement status=%d body=%s", status, body)
		}
	})

	t.Run("summaries, removed exports, and AI unavailable", func(t *testing.T) {
		status, _, body = researcher.request(t, http.MethodGet, "/api/v1/summaries", nil)
		if status != http.StatusOK || !strings.Contains(string(body), "cards_by_status") {
			t.Fatalf("summaries status=%d body=%s", status, body)
		}
		for _, path := range []string{"/api/v1/research-cards/export.csv", "/api/v1/research-cards/export.xlsx"} {
			status, _, body = researcher.request(t, http.MethodGet, path, nil)
			if status != http.StatusNotFound {
				t.Fatalf("removed export route %s status=%d body=%s", path, status, body)
			}
		}
		status, _, body = researcher.request(t, http.MethodPost, "/api/v1/ai/conclusion-draft", map[string]any{"research_card_id": cardID})
		if status != http.StatusServiceUnavailable || !strings.Contains(string(body), "ai_unavailable") {
			t.Fatalf("AI unavailable status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodGet, "/api/v1/audit", nil)
		if status != http.StatusForbidden {
			t.Fatalf("researcher audit status=%d body=%s", status, body)
		}
	})

	t.Run("workflow RBAC transitions", func(t *testing.T) {
		status, _, body = manager.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": "manager", "password": "Manager123!"})
		if status != http.StatusOK {
			t.Fatalf("manager login status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{"research_type_id": typeID, "water_body_id": waterBodyID, "title": title + " manager rejection"})
		if status != http.StatusForbidden {
			t.Fatalf("manager create card status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/approve", cardID), map[string]any{})
		if status != http.StatusForbidden {
			t.Fatalf("researcher approve status=%d body=%s", status, body)
		}

		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/submit", cardID), map[string]any{})
		if status != http.StatusOK || !strings.Contains(string(body), `"status":"in_review"`) {
			t.Fatalf("submit status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/return", cardID), map[string]any{"comment": "Please clarify the sample"})
		if status != http.StatusOK || !strings.Contains(string(body), `"status":"draft"`) {
			t.Fatalf("return status=%d body=%s", status, body)
		}
		status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/submit", cardID), map[string]any{})
		if status != http.StatusOK || !strings.Contains(string(body), `"status":"in_review"`) {
			t.Fatalf("resubmit status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/approve", cardID), map[string]any{})
		if status != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
			t.Fatalf("approve status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/archive", cardID), map[string]any{})
		if status != http.StatusOK || !strings.Contains(string(body), `"status":"archived"`) {
			t.Fatalf("archive status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodGet, "/api/v1/audit", nil)
		if status != http.StatusForbidden {
			t.Fatalf("manager audit status=%d body=%s, want 403", status, body)
		}
		administrator := newAPIClient(t, server.URL)
		status, _, body = administrator.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{"login": "admin", "password": "ChangeMe123!"})
		if status != http.StatusOK {
			t.Fatalf("admin login status=%d body=%s", status, body)
		}
		status, _, body = administrator.request(t, http.MethodGet, "/api/v1/audit", nil)
		if status != http.StatusOK || !strings.Contains(string(body), "research_cards") {
			t.Fatalf("admin audit status=%d body=%s", status, body)
		}
		status, _, body = manager.request(t, http.MethodGet, "/api/v1/summaries", nil)
		if status != http.StatusOK || !strings.Contains(string(body), "archived") {
			t.Fatalf("manager summaries status=%d body=%s", status, body)
		}
	})

	status, _, body = researcher.request(t, http.MethodPost, "/api/v1/auth/logout", nil)
	if status != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", status, body)
	}
	status, _, body = researcher.request(t, http.MethodGet, "/api/v1/me", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("post-logout /me status=%d body=%s", status, body)
	}
}

func TestSampleWithoutExaminedCountRemainsUnknown(t *testing.T) {
	harness := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(harness.pool))
	t.Cleanup(server.Close)

	researcher := newAPIClient(t, server.URL)
	status, _, body := researcher.request(t, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"login": "researcher", "password": "Researcher123!",
	})
	if status != http.StatusOK {
		t.Fatalf("login status=%d body=%s", status, body)
	}

	status, _, body = researcher.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries status=%d body=%s", status, body)
	}
	dictionaries := decodeObject(t, body)
	typeID := firstDictionaryID(t, dictionaries, "research_types")
	waterBodyID := firstDictionaryID(t, dictionaries, "water_bodies")
	fishSpeciesID := firstDictionaryID(t, dictionaries, "fish_species")

	status, _, body = researcher.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": typeID, "water_body_id": waterBodyID, "title": "Unknown sample count",
	})
	if status != http.StatusOK {
		t.Fatalf("create card status=%d body=%s", status, body)
	}
	cardID := responseID(t, body)

	status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", cardID), map[string]any{
		"fish_species_id": fishSpeciesID,
	})
	if status != http.StatusCreated {
		t.Fatalf("create sample status=%d body=%s", status, body)
	}

	status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", cardID), map[string]any{
		"fish_species_id": fishSpeciesID, "examined_count": 0,
	})
	if status != http.StatusCreated {
		t.Fatalf("create zero-count sample status=%d body=%s", status, body)
	}

	status, _, body = researcher.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), nil)
	if status != http.StatusOK {
		t.Fatalf("get card status=%d body=%s", status, body)
	}
	var card struct {
		Samples []struct {
			ExaminedCount *int `json:"examined_count"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(body, &card); err != nil {
		t.Fatal(err)
	}
	if len(card.Samples) != 2 || card.Samples[0].ExaminedCount != nil ||
		card.Samples[1].ExaminedCount == nil || *card.Samples[1].ExaminedCount != 0 {
		t.Fatalf("examined_count = %#v, want [null, 0]", card.Samples)
	}
}
