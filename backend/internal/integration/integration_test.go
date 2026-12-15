package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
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

func TestScientificFieldContracts(t *testing.T) {
	harness := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(harness.pool))
	t.Cleanup(server.Close)
	client := loginAIClient(t, server.URL, "researcher", "Researcher123!")

	status, _, body := client.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries status=%d body=%s", status, body)
	}
	dictionaries := decodeObject(t, body)
	researchTypeID := firstDictionaryID(t, dictionaries, "research_types")
	waterBodyID := firstDictionaryID(t, dictionaries, "water_bodies")
	fishSpeciesID := firstDictionaryID(t, dictionaries, "fish_species")
	methodID := firstDictionaryID(t, dictionaries, "research_methods")
	parasiteID := firstDictionaryID(t, dictionaries, "parasites")
	localizationID := firstDictionaryID(t, dictionaries, "organ_localizations")
	indicatorID := firstDictionaryID(t, dictionaries, "indicators")
	sanitaryStatusID := firstDictionaryID(t, dictionaries, "sanitary_statuses")

	textIndicatorID, err := func() (int, error) {
		var id int
		err := harness.pool.QueryRow(t.Context(), `
INSERT INTO indicator_definitions (category, code, name, unit_id, value_kind)
SELECT 'Интеграционные тесты', 'contract_text', 'Контрактный текст', id, 'text'
FROM units WHERE code = 'unit'
RETURNING id`).Scan(&id)
		return id, err
	}()
	if err != nil {
		t.Fatalf("insert text indicator: %v", err)
	}
	booleanIndicatorID, err := func() (int, error) {
		var id int
		err := harness.pool.QueryRow(t.Context(), `
INSERT INTO indicator_definitions (category, code, name, unit_id, value_kind)
SELECT 'Интеграционные тесты', 'contract_boolean', 'Контрактный флаг', id, 'boolean'
FROM units WHERE code = 'unit'
RETURNING id`).Scan(&id)
		return id, err
	}()
	if err != nil {
		t.Fatalf("insert boolean indicator: %v", err)
	}

	cardID := func() int {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
			"research_type_id": researchTypeID, "water_body_id": waterBodyID, "title": "Scientific field contract",
		})
		if status != http.StatusOK {
			t.Fatalf("create card status=%d body=%s", status, body)
		}
		return responseID(t, body)
	}()
	samplePath := ""
	readCard := func() map[string]any {
		t.Helper()
		status, _, body := client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", cardID), nil)
		if status != http.StatusOK {
			t.Fatalf("get card status=%d body=%s", status, body)
		}
		return decodeObject(t, body)
	}
	snapshot := func() map[string]any {
		t.Helper()
		return readCard()
	}
	assertError := func(method, path string, payload any, wantStatus int, wantCode string) {
		t.Helper()
		before := snapshot()
		status, _, body := client.request(t, method, path, payload)
		if status != wantStatus {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, status, wantStatus, body)
		}
		if wantCode != "" && decodeObject(t, body)["code"] != wantCode {
			t.Fatalf("%s %s error=%s want code %q", method, path, body, wantCode)
		}
		if after := snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s %s changed card on refusal:\nbefore=%s\nafter=%s", method, path, mustJSON(before), mustJSON(after))
		}
	}

	status, _, body = client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", cardID), map[string]any{"method_id": methodID, "note": "  контроль  "})
	if status != http.StatusCreated {
		t.Fatalf("create method status=%d body=%s", status, body)
	}
	methods := aiObjects(t, readCard(), "methods")
	if len(methods) != 1 || methods[0]["method_id"] != float64(methodID) || methods[0]["note"] != "контроль" {
		t.Fatalf("method round-trip=%s", mustJSON(methods))
	}
	secondCardStatus, _, secondCardBody := client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
		"research_type_id": researchTypeID, "water_body_id": waterBodyID, "title": "Second scientific field contract",
	})
	if secondCardStatus != http.StatusOK {
		t.Fatalf("create second card status=%d body=%s", secondCardStatus, secondCardBody)
	}
	secondCardID := responseID(t, secondCardBody)
	status, _, body = client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", secondCardID), map[string]any{"method_id": methodID, "note": "   "})
	if status != http.StatusCreated {
		t.Fatalf("create method with blank note status=%d body=%s", status, body)
	}
	secondCardStatus, _, secondCardBody = client.request(t, http.MethodGet, fmt.Sprintf("/api/v1/research-cards/%d/", secondCardID), nil)
	if secondCardStatus != http.StatusOK {
		t.Fatalf("get second card status=%d body=%s", secondCardStatus, secondCardBody)
	}
	secondMethods := aiObjects(t, decodeObject(t, secondCardBody), "methods")
	if len(secondMethods) != 1 || secondMethods[0]["note"] != nil {
		t.Fatalf("blank method note round-trip=%s", mustJSON(secondMethods))
	}
	assertError(http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", cardID), map[string]any{"method_id": methodID, "note": "duplicate"}, http.StatusBadRequest, "invalid_method")
	for _, invalidID := range []any{nil, 0, 999999999, 2147483648} {
		payload := map[string]any{"note": "invalid"}
		if invalidID != nil {
			payload["method_id"] = invalidID
		}
		assertError(http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", cardID), payload, http.StatusBadRequest, "invalid_method")
	}

	status, _, body = client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", cardID), map[string]any{
		"fish_species_id": fishSpeciesID, "examined_count": 7, "fish_age": "adult", "sample_weight_or_size": strings.Repeat("x", 100),
	})
	if status != http.StatusCreated {
		t.Fatalf("create sample status=%d body=%s", status, body)
	}
	sampleID := responseID(t, body)
	samplePath = fmt.Sprintf("/api/v1/research-cards/%d/samples/%d", cardID, sampleID)
	samples := func() []map[string]any { return aiObjects(t, readCard(), "samples") }
	assertSample := func(check func(map[string]any)) {
		t.Helper()
		values := samples()
		if len(values) != 1 {
			t.Fatalf("samples=%s", mustJSON(values))
		}
		check(values[0])
	}
	assertSample(func(s map[string]any) {
		if s["examined_count"] != float64(7) || s["sample_weight_or_size"] != strings.Repeat("x", 100) {
			t.Fatalf("created sample round-trip=%s", mustJSON(s))
		}
		for _, key := range []string{"sanitary_status_id", "fish_age", "note"} {
			if _, present := s[key]; !present {
				t.Fatalf("sample response omitted nullable key %q: %s", key, mustJSON(s))
			}
		}
		if got, ok := s["parasites_in_muscles_absent"]; !ok || got != false {
			t.Fatalf("omitted parasites_in_muscles_absent should default to false: %s", mustJSON(s))
		}
	})
	status, _, body = client.request(t, http.MethodPatch, samplePath, map[string]any{"sample_weight_or_size": strings.Repeat("x", 100)})
	if status != http.StatusOK {
		t.Fatalf("patch maximum sample size status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		if s["sample_weight_or_size"] != strings.Repeat("x", 100) {
			t.Fatalf("maximum sample size round-trip=%s", mustJSON(s))
		}
	})
	assertError(http.MethodPatch, samplePath, map[string]any{}, http.StatusBadRequest, "empty_update")
	for _, invalid := range []map[string]any{
		{"examined_count": -1}, {"examined_count": 2147483648},
		{"sanitary_status_id": 999999999}, {"fish_age": strings.Repeat("я", 51)},
		{"sample_weight_or_size": strings.Repeat("x", 101)},
	} {
		assertError(http.MethodPatch, samplePath, invalid, http.StatusBadRequest, "invalid_sample")
	}
	for _, age := range []string{strings.Repeat("я", 50)} {
		status, _, body = client.request(t, http.MethodPatch, samplePath, map[string]any{"fish_age": age})
		if status != http.StatusOK {
			t.Fatalf("patch Unicode age status=%d body=%s", status, body)
		}
		assertSample(func(s map[string]any) {
			if s["fish_age"] != age || s["examined_count"] != float64(7) {
				t.Fatalf("sample partial patch round-trip=%s", mustJSON(s))
			}
		})
	}
	status, _, body = client.request(t, http.MethodPatch, samplePath, map[string]any{"note": "partial"})
	if status != http.StatusOK {
		t.Fatalf("patch sample note status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		if s["note"] != "partial" || s["examined_count"] != float64(7) || s["fish_age"] != strings.Repeat("я", 50) {
			t.Fatalf("patch note changed other sample fields: %s", mustJSON(s))
		}
	})
	for _, patch := range []struct {
		payload map[string]any
		key     string
		want    any
	}{
		{map[string]any{"examined_count": 0}, "examined_count", float64(0)},
		{map[string]any{"parasites_in_muscles_absent": true}, "parasites_in_muscles_absent", true},
		{map[string]any{"parasites_in_muscles_absent": false}, "parasites_in_muscles_absent", false},
		{map[string]any{"sanitary_status_id": sanitaryStatusID}, "sanitary_status_id", float64(sanitaryStatusID)},
		{map[string]any{"sample_weight_or_size": "size"}, "sample_weight_or_size", "size"},
	} {
		status, _, body = client.request(t, http.MethodPatch, samplePath, patch.payload)
		if status != http.StatusOK {
			t.Fatalf("patch sample %v status=%d body=%s", patch.payload, status, body)
		}
		assertSample(func(s map[string]any) {
			if got := s[patch.key]; !reflect.DeepEqual(got, patch.want) {
				t.Fatalf("patch %v round-trip %s=%v want %v", patch.payload, patch.key, got, patch.want)
			}
		})
	}
	for _, operation := range []struct {
		method, suffix string
		payload         any
	}{
		{http.MethodPatch, "", map[string]any{"note": "wrong card"}},
		{http.MethodPost, "/measurements", map[string]any{"indicator_id": indicatorID, "numeric_value": 1}},
		{http.MethodPost, "/parasitology", map[string]any{"parasite_id": parasiteID}},
	} {
		assertError(operation.method, fmt.Sprintf("/api/v1/research-cards/%d/samples/%d%s", cardID+1, sampleID, operation.suffix), operation.payload, http.StatusNotFound, "not_found")
	}

	findingPath := samplePath + "/parasitology"
	status, _, body = client.request(t, http.MethodPost, findingPath, map[string]any{"parasite_id": parasiteID})
	if status != http.StatusCreated {
		t.Fatalf("create finding without metrics status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		findings := aiObjects(t, s, "parasitology_findings")
		if len(findings) != 1 {
			t.Fatalf("finding null metrics round-trip=%s", mustJSON(findings))
		}
		for _, key := range []string{"infected_count", "extensity_percent", "intensity_mean", "amplitude_min", "amplitude_max", "abundance_index", "average_number"} {
			if _, present := findings[0][key]; !present || findings[0][key] != nil {
				t.Fatalf("finding expected nullable %s=null: %s", key, mustJSON(findings[0]))
			}
		}
	})
	for _, invalid := range []map[string]any{
		{"parasite_id": 999999999}, {"parasite_id": parasiteID, "localization_id": 999999999},
		{"parasite_id": parasiteID, "infected_count": -1}, {"parasite_id": parasiteID, "infected_count": 2147483648},
		{"parasite_id": parasiteID, "extensity_percent": -0.01}, {"parasite_id": parasiteID, "extensity_percent": 100.01},
		{"parasite_id": parasiteID, "intensity_mean": -0.01}, {"parasite_id": parasiteID, "amplitude_min": -1},
		{"parasite_id": parasiteID, "amplitude_max": 2147483648}, {"parasite_id": parasiteID, "abundance_index": -0.01},
		{"parasite_id": parasiteID, "average_number": -0.01}, {"parasite_id": parasiteID, "amplitude_min": 2, "amplitude_max": 1},
	} {
		assertError(http.MethodPost, findingPath, invalid, http.StatusBadRequest, "invalid_finding")
	}
	status, _, body = client.request(t, http.MethodPost, findingPath, map[string]any{
		"parasite_id": parasiteID, "localization_id": localizationID, "infected_count": 0,
		"extensity_percent": 0, "intensity_mean": 1.2345, "amplitude_min": 2, "amplitude_max": 2,
		"abundance_index": 0, "average_number": 0,
	})
	if status != http.StatusCreated {
		t.Fatalf("create finding with metrics status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		findings := aiObjects(t, s, "parasitology_findings")
		if len(findings) != 2 || findings[1]["localization_id"] != float64(localizationID) ||
			findings[1]["infected_count"] != float64(0) || findings[1]["extensity_percent"] != float64(0) ||
			findings[1]["intensity_mean"] != 1.2345 || findings[1]["amplitude_min"] != float64(2) ||
			findings[1]["amplitude_max"] != float64(2) || findings[1]["abundance_index"] != float64(0) ||
			findings[1]["average_number"] != float64(0) {
			t.Fatalf("finding metrics round-trip=%s", mustJSON(findings))
		}
	})
	status, _, body = client.request(t, http.MethodPost, findingPath, map[string]any{"parasite_id": parasiteID, "extensity_percent": 100})
	if status != http.StatusCreated {
		t.Fatalf("maximum extensity status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		findings := aiObjects(t, s, "parasitology_findings")
		if len(findings) != 3 || findings[2]["extensity_percent"] != float64(100) {
			t.Fatalf("maximum extensity round-trip=%s", mustJSON(findings))
		}
	})
	status, _, body = client.request(t, http.MethodPost, findingPath, map[string]any{
		"parasite_id": parasiteID, "infected_count": 2147483647, "amplitude_min": 2147483647, "amplitude_max": 2147483647,
	})
	if status != http.StatusCreated {
		t.Fatalf("create int32 boundary finding status=%d body=%s", status, body)
	}
	assertSample(func(s map[string]any) {
		findings := aiObjects(t, s, "parasitology_findings")
		if len(findings) != 4 || findings[3]["infected_count"] != float64(2147483647) ||
			findings[3]["amplitude_min"] != float64(2147483647) || findings[3]["amplitude_max"] != float64(2147483647) {
			t.Fatalf("int32 finding boundaries round-trip=%s", mustJSON(findings))
		}
	})

	measurementPath := samplePath + "/measurements"
	for _, invalid := range []map[string]any{
		{"indicator_id": indicatorID}, {"indicator_id": 999999999, "numeric_value": 1},
		{"indicator_id": booleanIndicatorID},
		{"indicator_id": indicatorID, "value_qualifier": "unknown", "numeric_value": 1},
		{"indicator_id": indicatorID, "uncertainty_value": -0.1, "numeric_value": 1},
		{"indicator_id": indicatorID, "raw_display_value": strings.Repeat("x", 101)},
	} {
		assertError(http.MethodPost, measurementPath, invalid, http.StatusBadRequest, "invalid_measurement")
	}
	measurements := []map[string]any{
		{"indicator_id": indicatorID, "numeric_value": 0},
		{"indicator_id": indicatorID, "numeric_value": 1, "value_qualifier": "less_than", "uncertainty_value": 0, "raw_display_value": "< 1"},
		{"indicator_id": indicatorID, "numeric_value": 1, "value_qualifier": "greater_than", "uncertainty_value": 0.125},
		{"indicator_id": indicatorID, "value_qualifier": "not_detected", "uncertainty_value": nil, "raw_display_value": "ND"},
		{"indicator_id": textIndicatorID, "text_value": "trace"},
		{"indicator_id": booleanIndicatorID, "boolean_value": false},
		{"indicator_id": booleanIndicatorID, "boolean_value": true},
		{"indicator_id": indicatorID, "numeric_value": 2, "raw_display_value": strings.Repeat("x", 100)},
	}
	for index, value := range measurements {
		status, _, body = client.request(t, http.MethodPost, measurementPath, value)
		if status != http.StatusCreated {
			t.Fatalf("create measurement %v status=%d body=%s", value, status, body)
		}
		assertSample(func(s map[string]any) {
			values := aiObjects(t, s, "measurements")
			if len(values) != index+1 || values[index]["indicator_id"] != float64(value["indicator_id"].(int)) {
				t.Fatalf("measurement round-trip after POST %d=%s", index, mustJSON(values))
			}
		})
	}
	assertSample(func(s map[string]any) {
		values := aiObjects(t, s, "measurements")
		for _, value := range values {
			for _, key := range []string{"numeric_value", "text_value", "boolean_value", "uncertainty_value", "raw_display_value"} {
				if _, present := value[key]; !present {
					t.Fatalf("measurement response omitted nullable key %q: %s", key, mustJSON(value))
				}
			}
		}
		if len(values) != len(measurements) || values[0]["numeric_value"] != float64(0) ||
			values[0]["value_qualifier"] != "exact" ||
			values[1]["value_qualifier"] != "less_than" || values[1]["uncertainty_value"] != float64(0) ||
			values[1]["raw_display_value"] != "< 1" || values[2]["value_qualifier"] != "greater_than" ||
			values[2]["uncertainty_value"] != 0.125 || values[3]["value_qualifier"] != "not_detected" ||
			values[3]["uncertainty_value"] != nil || values[4]["text_value"] != "trace" ||
			values[5]["boolean_value"] != false || values[6]["boolean_value"] != true ||
			values[7]["raw_display_value"] != strings.Repeat("x", 100) {
			t.Fatalf("measurement round-trip=%s", mustJSON(values))
		}
	})
	// A refused operation against a submitted card must leave all scientific records unchanged.
	status, _, body = client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/submit", cardID), nil)
	if status != http.StatusOK {
		t.Fatalf("submit card status=%d body=%s", status, body)
	}
	for _, operation := range []struct {
		method, path string
		payload      any
	}{
		{http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/methods", cardID), map[string]any{"method_id": methodID}},
		{http.MethodPatch, samplePath, map[string]any{"note": "immutable"}},
		{http.MethodPost, findingPath, map[string]any{"parasite_id": parasiteID}},
		{http.MethodPost, measurementPath, map[string]any{"indicator_id": indicatorID, "numeric_value": 3}},
	} {
		assertError(operation.method, operation.path, operation.payload, http.StatusConflict, "immutable_card")
	}
}
