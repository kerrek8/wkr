package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthenticatedUsersCanCreateAndEditReferencesButCannotManageActivation(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	unauthenticated := newAPIClient(t, server.URL)
	status, _, body := unauthenticated.request(t, http.MethodGet, "/api/v1/admin/references", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("list references without authentication: %d %s", status, body)
	}
	status, _, body = unauthenticated.request(t, http.MethodPost, "/api/v1/admin/references/fish_species", map[string]string{"code": "anonymous-created", "common_name": "Anonymous fish", "ecological_group": "Не определена"})
	if status != http.StatusUnauthorized {
		t.Fatalf("create reference without authentication: %d %s", status, body)
	}
	client := newAPIClient(t, server.URL)
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "researcher", "password": "Researcher123!"})
	if status != http.StatusOK {
		t.Fatalf("login: %d %s", status, body)
	}

	status, _, body = client.request(t, http.MethodGet, "/api/v1/admin/references", nil)
	if status != http.StatusOK {
		t.Fatalf("list reference definitions: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodGet, "/api/v1/admin/references/fish_species", nil)
	if status != http.StatusOK {
		t.Fatalf("list fish species: %d %s", status, body)
	}

	var speciesID int32
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM fish_species ORDER BY id LIMIT 1`).Scan(&speciesID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/admin/references/fish_species/%d", speciesID)
	status, _, body = client.request(t, http.MethodPatch, path, map[string]string{"common_name": "Edited by researcher"})
	if status != http.StatusOK {
		t.Fatalf("edit reference as researcher: %d %s", status, body)
	}
	var editedName string
	if err := h.pool.QueryRow(context.Background(), `SELECT common_name FROM fish_species WHERE id = $1`, speciesID).Scan(&editedName); err != nil {
		t.Fatal(err)
	}
	if editedName != "Edited by researcher" {
		t.Fatalf("reference value = %q", editedName)
	}

	status, _, body = client.request(t, http.MethodPost, "/api/v1/admin/references/fish_species", map[string]string{"code": "researcher-created", "common_name": "Researcher-created fish", "ecological_group": "Не определена"})
	if status != http.StatusCreated {
		t.Fatalf("create reference as researcher: %d %s", status, body)
	}
	var createdName string
	if err := h.pool.QueryRow(context.Background(), `SELECT common_name FROM fish_species WHERE code = 'researcher-created'`).Scan(&createdName); err != nil {
		t.Fatal(err)
	}
	if createdName != "Researcher-created fish" {
		t.Fatalf("created reference name = %q", createdName)
	}
	status, _, body = client.request(t, http.MethodPost, path+"/deactivate", map[string]string{})
	if status != http.StatusForbidden {
		t.Fatalf("deactivate reference as researcher: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPatch, path, map[string]bool{"is_active": true})
	if status != http.StatusForbidden {
		t.Fatalf("activate reference as researcher: %d %s", status, body)
	}
	admin := newAPIClient(t, server.URL)
	status, _, body = admin.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusOK {
		t.Fatalf("admin login: %d %s", status, body)
	}
	status, _, body = admin.request(t, http.MethodPost, path+"/deactivate", map[string]string{})
	if status != http.StatusOK {
		t.Fatalf("deactivate reference as admin: %d %s", status, body)
	}
	status, _, body = admin.request(t, http.MethodPatch, path, map[string]bool{"is_active": true})
	if status != http.StatusOK {
		t.Fatalf("activate reference as admin: %d %s", status, body)
	}
}
