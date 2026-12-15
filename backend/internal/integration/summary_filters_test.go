package integration

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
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
func TestRegistrySummaryParity(t *testing.T) {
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
	var dept, otherDept, ownerID int
	if err := h.pool.QueryRow(t.Context(), `SELECT d.id, u.id FROM users u JOIN departments d ON d.id=u.department_id WHERE u.login='researcher'`).Scan(&dept, &ownerID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `INSERT INTO departments (organization_id,name) SELECT organization_id,'Parity other department' FROM departments WHERE id=$1 RETURNING id`, dept).Scan(&otherDept); err != nil {
		t.Fatal(err)
	}
	var coworkerID, foreignID int
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO users (department_id,role_id,full_name,login,password_hash)
SELECT $1,r.id,'Parity coworker','parity_coworker',crypt('TestPassword123!',gen_salt('bf')) FROM roles r WHERE r.code='researcher'`, dept); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO users (department_id,role_id,full_name,login,password_hash)
SELECT $1,r.id,'Parity foreign','parity_foreign',crypt('TestPassword123!',gen_salt('bf')) FROM roles r WHERE r.code='researcher'`, otherDept); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE login='parity_coworker'`).Scan(&coworkerID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE login='parity_foreign'`).Scan(&foreignID); err != nil {
		t.Fatal(err)
	}
	coworker := loginAIClient(t, server.URL, "parity_coworker", "TestPassword123!")
	foreign := loginAIClient(t, server.URL, "parity_foreign", "TestPassword123!")

	// Use a seed water body and create a second one so the filter test does not
	// depend on how many active water bodies the seed data contains.
	type place struct{ water, zone, species int }
	places := make([]place, 2)
	var basinID int
	if err := h.pool.QueryRow(t.Context(), `SELECT id,basin_id FROM water_bodies WHERE is_active ORDER BY id LIMIT 1`).Scan(&places[0].water, &basinID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT COALESCE(zone_id,0) FROM water_bodies WHERE id=$1`, places[0].water).Scan(&places[0].zone); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	if places[0].zone == 0 {
		if err := h.pool.QueryRow(t.Context(), `INSERT INTO zones(basin_id,code,name) VALUES($1,$2,$3) RETURNING id`, basinID, "parity-existing-"+suffix, "Parity existing "+suffix).Scan(&places[0].zone); err != nil {
			t.Fatal(err)
		}
		if _, err := h.pool.Exec(t.Context(), `UPDATE water_bodies SET zone_id=$1 WHERE id=$2`, places[0].zone, places[0].water); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.pool.QueryRow(t.Context(), `INSERT INTO zones(basin_id,code,name) VALUES($1,$2,$3) RETURNING id`, basinID, "parity-new-"+suffix, "Parity new "+suffix).Scan(&places[1].zone); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `INSERT INTO water_bodies(basin_id,zone_id,name,district) VALUES($1,$2,$3,$4) RETURNING id`, basinID, places[1].zone, "Parity water body "+suffix, "Parity district").Scan(&places[1].water); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `SELECT id FROM fish_species WHERE is_active ORDER BY id LIMIT 1`).Scan(&places[0].species); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(t.Context(), `INSERT INTO fish_species(code,common_name,ecological_group) VALUES($1,$2,'parity') RETURNING id`, "parity-species-"+suffix, "Parity species "+suffix).Scan(&places[1].species); err != nil {
		t.Fatal(err)
	}

	marker := fmt.Sprintf("СводкаМаркерПроверка%d", time.Now().UnixNano())
	conclusionMarker := marker + " conclusion"
	sampleNoteMarker := marker + " sample note"
	makeCard := func(client *apiClient, who, placeIndex int, title, conclusion, start string) int {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, "/api/v1/research-cards/", map[string]any{
			"research_type_id": firstDictionaryID(t, dict, "research_types"), "water_body_id": places[placeIndex].water,
			"title": title, "conclusion": conclusion, "catch_date_start": start,
		})
		if status != http.StatusOK {
			t.Fatalf("create %s: %d %s", title, status, body)
		}
		id := responseID(t, body)
		if _, err := h.pool.Exec(t.Context(), `UPDATE research_cards SET created_by=$1 WHERE id=$2`, who, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := makeCard(researcher, ownerID, 0, "Parity A", marker+" conclusion", "2026-03-01")
	b := makeCard(researcher, ownerID, 1, "Parity B", "", "2026-03-02")
	c := makeCard(coworker, coworkerID, 0, "Parity C", "", "2026-03-01")
	d := makeCard(foreign, foreignID, 1, "Parity D", "", "2026-03-02")
	addSample := func(client *apiClient, id, species int, note string) {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/samples", id), map[string]any{"fish_species_id": species, "examined_count": 1, "note": note})
		if status != http.StatusCreated {
			t.Fatalf("sample: %d %s", status, body)
		}
	}
	addSample(researcher, a, places[0].species, "")
	addSample(researcher, a, places[0].species, "")
	addSample(researcher, b, places[1].species, marker+" sample note")
	addSample(coworker, c, places[0].species, "")
	addSample(foreign, d, places[1].species, "")
	status, _, body = researcher.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/submit", b), map[string]string{"comment": ""})
	if status != http.StatusOK {
		t.Fatalf("submit B: %d %s", status, body)
	}

	filters := []struct {
		name   string
		values url.Values
		want   []int
	}{
		{"all", url.Values{}, []int{a, b}}, {"title", url.Values{"q": {"Parity A"}}, []int{a}},
		{"conclusion", url.Values{"q": {conclusionMarker}}, []int{a}}, {"sample note", url.Values{"q": {sampleNoteMarker}}, []int{b}},
		{"number", url.Values{"q": {"НИР-"}}, []int{a, b}}, {"water body", url.Values{"water_body_id": {fmt.Sprint(places[0].water)}}, []int{a}},
		{"zone", url.Values{"zone_id": {fmt.Sprint(places[1].zone)}}, []int{b}},
		{"species", url.Values{"fish_species_id": {fmt.Sprint(places[1].species)}}, []int{b}},
		{"executor", url.Values{"executor_id": {fmt.Sprint(ownerID)}}, []int{a, b}},
		{"department", url.Values{"filter_department_id": {fmt.Sprint(dept)}}, []int{a, b}},
		{"draft", url.Values{"status": {"draft"}}, []int{a}},
		{"in review", url.Values{"status": {"in_review"}}, []int{b}},
		{"inclusive date", url.Values{"date_from": {"2026-03-01"}, "date_to": {"2026-03-02"}}, []int{a, b}},
		{"combined", url.Values{"date_from": {"2026-03-02"}, "zone_id": {fmt.Sprint(places[1].zone)}, "fish_species_id": {fmt.Sprint(places[1].species)}, "executor_id": {fmt.Sprint(ownerID)}}, []int{b}},
		{"zero", url.Values{"q": {"no parity hit"}}, []int{}},
	}
	for _, caller := range []struct {
		name     string
		client   *apiClient
		expected []int
	}{{"researcher", researcher, []int{a, b}}, {"manager", manager, []int{a, b, c}}, {"admin", admin, []int{a, b, c, d}}} {
		for _, filter := range filters {
			t.Run(caller.name+"/"+filter.name, func(t *testing.T) {
				expected := filter.want
				switch filter.name {
				case "all", "number", "inclusive date":
					expected = caller.expected
				case "water body":
					if caller.name != "researcher" {
						expected = []int{a, c}
					}
				case "zone", "species":
					if caller.name == "admin" {
						expected = []int{b, d}
					}
				case "department":
					if caller.name != "researcher" {
						expected = []int{a, b, c}
					}
				case "draft":
					if caller.name == "manager" {
						expected = []int{a, c}
					} else if caller.name == "admin" {
						expected = []int{a, c, d}
					}
				}
				if filter.name == "zero" {
					expected = []int{}
				}
				values := url.Values{}
				for k, v := range filter.values {
					values[k] = v
				}
				if filter.name == "all" {
					values = url.Values{}
				}
				query := values.Encode()
				ids := []int{}
				total := -1
				page := 1

				for {
					u := fmt.Sprintf("/api/v1/research-cards/?%s&page_size=1&page=%d", query, page)
					status, _, body := caller.client.request(t, http.MethodGet, u, nil)
					if status != http.StatusOK {
						t.Fatalf("registry: %d %s", status, body)
					}
					obj := decodeObject(t, body)
					if total < 0 {
						total = aiInt(t, obj, "total")
					} else if total != aiInt(t, obj, "total") {
						t.Fatalf("changing total across pages")
					}
					items := aiObjects(t, obj, "items")
					if len(items) == 0 {
						break
					}
					id := aiInt(t, items[0], "id")
					for _, seen := range ids {
						if seen == id {
							t.Fatalf("duplicate card %d", id)
						}
					}
					ids = append(ids, id)
					page++
				}
				if len(ids) != len(expected) {
					t.Fatalf("registry IDs=%v want=%v", ids, expected)
				}
				seen := make(map[int]struct{}, len(ids))
				for _, id := range ids {
					seen[id] = struct{}{}
				}
				for _, id := range expected {
					if _, ok := seen[id]; !ok {
						t.Fatalf("registry IDs=%v missing expected=%d (all expected=%v)", ids, id, expected)
					}
				}
				status, _, body := caller.client.request(t, http.MethodGet, "/api/v1/summaries?"+query, nil)
				if status != http.StatusOK {
					t.Fatalf("summaries: %d %s", status, body)
				}
				counts := map[string]int{}
				sum := 0
				for _, row := range aiObjects(t, decodeObject(t, body), "cards_by_status") {
					n := aiInt(t, row, "count")
					counts[aiString(t, row, "status")] += n
					sum += n
				}
				if sum != len(expected) || total != len(expected) {
					t.Fatalf("totals registry=%d summary=%d expected=%d", total, sum, len(expected))
				}
				wantCounts := map[string]int{}
				if len(expected) > 0 {
					for _, id := range expected {
						if id == b {
							wantCounts["in_review"]++
						} else {
							wantCounts["draft"]++
						}
					}
				}
				if fmt.Sprint(counts) != fmt.Sprint(wantCounts) {
					t.Fatalf("status counts=%v want=%v", counts, wantCounts)
				}
			})
		}
	}
}

func aiString(t *testing.T, object map[string]any, key string) string {
	t.Helper()
	value, ok := object[key].(string)
	if !ok {
		t.Fatalf("%s is not a string: %#v", key, object[key])
	}
	return value
}
