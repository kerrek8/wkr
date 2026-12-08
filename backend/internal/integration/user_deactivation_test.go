package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdministratorDeactivatesUserAndRevokesSessions(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	admin := loginAIClient(t, server.URL, "admin", "ChangeMe123!")
	researcher := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	var adminID, researcherID int
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE login='admin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE login='researcher'`).Scan(&researcherID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/admin/users/%d/deactivate", researcherID)
	status, _, body := researcher.request(t, http.MethodPost, path, nil)
	if status != http.StatusForbidden {
		t.Fatalf("non-admin: %d %s", status, body)
	}
	status, _, body = admin.request(t, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/deactivate", adminID), nil)
	if status != http.StatusConflict {
		t.Fatalf("last administrator: %d %s", status, body)
	}
	status, _, body = admin.request(t, http.MethodPost, path, nil)
	if status != http.StatusOK {
		t.Fatalf("deactivate: %d %s", status, body)
	}
	status, _, body = researcher.request(t, http.MethodGet, "/api/v1/me", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked session: %d %s", status, body)
	}
	status, _, body = researcher.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "researcher", "password": "Researcher123!"})
	if status != http.StatusUnauthorized {
		t.Fatalf("disabled login: %d %s", status, body)
	}
	var sessions int
	if err := h.pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE user_id=$1`, researcherID).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("sessions=%d error=%v", sessions, err)
	}
}
