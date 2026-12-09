package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkflowTransitionsRespectCardVisibility(t *testing.T) {
	h := newIntegrationHarness(t)
	_, err := h.pool.Exec(context.Background(), `
INSERT INTO departments (organization_id, name)
SELECT organization_id, 'Other department' FROM departments WHERE name = 'Лаборатория НИР';
INSERT INTO users (department_id, role_id, full_name, login, password_hash)
SELECT d.id, r.id, seed.login, seed.login, crypt('TestPassword123!', gen_salt('bf'))
FROM (VALUES
    ('Лаборатория НИР', 'researcher', 'other_researcher'),
    ('Other department', 'researcher', 'foreign_researcher'),
    ('Other department', 'lab_manager', 'foreign_manager')
) AS seed(department, role, login)
JOIN departments d ON d.name = seed.department
JOIN roles r ON r.code = seed.role`)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	owner := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	other := loginAIClient(t, server.URL, "other_researcher", "TestPassword123!")
	manager := loginAIClient(t, server.URL, "manager", "Manager123!")
	foreign := loginAIClient(t, server.URL, "foreign_manager", "TestPassword123!")
	foreignOwner := loginAIClient(t, server.URL, "foreign_researcher", "TestPassword123!")
	admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")

	status, _, body := owner.request(t, http.MethodGet, "/api/v1/dictionaries", nil)
	if status != http.StatusOK {
		t.Fatalf("dictionaries: %d %s", status, body)
	}
	dict := decodeObject(t, body)
	payload := map[string]any{"research_type_id": firstDictionaryID(t, dict, "research_types"), "water_body_id": firstDictionaryID(t, dict, "water_bodies"), "title": "Visibility test"}
	status, _, body = owner.request(t, http.MethodPost, "/api/v1/research-cards/", payload)
	if status != http.StatusOK {
		t.Fatalf("create card: %d %s", status, body)
	}
	cardID := responseID(t, body)
	transition := func(client *apiClient, id int, action string, want int) {
		t.Helper()
		status, _, body := client.request(t, http.MethodPost, fmt.Sprintf("/api/v1/research-cards/%d/%s", id, action), map[string]string{"comment": "correction"})
		if status != want {
			t.Fatalf("%s: status=%d want=%d body=%s", action, status, want, body)
		}
	}

	transition(other, cardID, "submit", http.StatusConflict)
	transition(owner, cardID, "submit", http.StatusOK)
	transition(foreign, cardID, "return", http.StatusConflict)
	transition(foreign, cardID, "approve", http.StatusConflict)
	transition(manager, cardID, "return", http.StatusOK)
	transition(owner, cardID, "submit", http.StatusOK)
	transition(manager, cardID, "approve", http.StatusOK)
	transition(foreign, cardID, "archive", http.StatusConflict)
	transition(manager, cardID, "archive", http.StatusOK)

	status, _, body = foreignOwner.request(t, http.MethodPost, "/api/v1/research-cards/", payload)
	if status != http.StatusOK {
		t.Fatalf("create foreign card: %d %s", status, body)
	}
	foreignCardID := responseID(t, body)
	transition(admin, foreignCardID, "submit", http.StatusOK)
	transition(admin, foreignCardID, "approve", http.StatusOK)
	transition(admin, foreignCardID, "archive", http.StatusOK)
}
