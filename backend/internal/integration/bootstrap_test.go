package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vniro/web-mvp/backend/internal/service"
)

func TestFirstAdministratorBootstrap(t *testing.T) {
	h := newEmptyIntegrationHarness(t)
	ctx := context.Background()
	var departmentID int32
	if err := h.pool.QueryRow(ctx, `SELECT id FROM departments ORDER BY id LIMIT 1`).Scan(&departmentID); err != nil {
		t.Fatal(err)
	}
	var users int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil || users != 0 {
		t.Fatalf("fresh database users=%d error=%v", users, err)
	}
	if err := service.BootstrapFirstAdmin(ctx, h.pool, "first", "First admin", departmentID, "short"); err == nil {
		t.Fatal("short password accepted")
	}
	type outcome struct {
		login string
		err   error
	}
	results := make(chan outcome, 2)
	for _, login := range []string{"first", "second"} {
		go func(login string) {
			results <- outcome{login, service.BootstrapFirstAdmin(ctx, h.pool, login, "First admin", departmentID, "temporary-password-123")}
		}(login)
	}
	winner, successes, rejected := "", 0, 0
	for range 2 {
		result := <-results
		switch {
		case result.err == nil:
			successes++
			winner = result.login
		case errors.Is(result.err, service.ErrBootstrapNotEmpty):
			rejected++
		default:
			t.Fatalf("bootstrap: %v", result.err)
		}
	}
	if successes != 1 || rejected != 1 {
		t.Fatalf("bootstrap successes=%d rejected=%d", successes, rejected)
	}
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := newAPIClient(t, server.URL)
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": winner, "password": "temporary-password-123"})
	user, ok := decodeObject(t, body)["user"].(map[string]any)
	if status != http.StatusOK || !ok || user["role"] != "admin" {
		t.Fatalf("bootstrap login: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "admin", "password": "ChangeMe123!"})
	if status != http.StatusUnauthorized {
		t.Fatalf("demo login: %d %s", status, body)
	}
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil || users != 1 {
		t.Fatalf("bootstrap users=%d error=%v", users, err)
	}
}
