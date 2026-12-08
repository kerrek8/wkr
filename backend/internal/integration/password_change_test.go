package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/service"
	"github.com/vniro/web-mvp/backend/internal/store"
)

func TestPasswordChangeRevokesSessionsAndRejectsStaleLogin(t *testing.T) {
	h := newIntegrationHarness(t)
	server := httptest.NewServer(integrationHandler(h.pool))
	defer server.Close()
	client := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	other := loginAIClient(t, server.URL, "researcher", "Researcher123!")
	sessions := service.NewSessionService(store.New(h.pool))
	user, oldHash, err := sessions.Authenticate(context.Background(), dto.LoginRequest{Login: "researcher", Password: "Researcher123!"})
	if err != nil {
		t.Fatal(err)
	}
	status, _, body := client.request(t, http.MethodPost, "/api/v1/auth/password", map[string]string{"current_password": "wrong", "new_password": "new-secure-password"})
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/password", map[string]string{"current_password": "Researcher123!", "new_password": "short"})
	if status != http.StatusBadRequest {
		t.Fatalf("short password: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/password", map[string]string{"current_password": "Researcher123!", "new_password": "new-secure-password"})
	if status != http.StatusOK {
		t.Fatalf("change password: %d %s", status, body)
	}
	status, _, body = other.request(t, http.MethodGet, "/api/v1/me", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("old session: %d %s", status, body)
	}
	if err := sessions.Create(context.Background(), user.ID, oldHash, "stale-token", time.Now().Add(time.Hour)); !errors.Is(err, service.ErrInvalidCredentials) {
		t.Fatalf("stale login accepted: %v", err)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "researcher", "password": "Researcher123!"})
	if status != http.StatusUnauthorized {
		t.Fatalf("old password: %d %s", status, body)
	}
	status, _, body = client.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"login": "researcher", "password": "new-secure-password"})
	if status != http.StatusOK {
		t.Fatalf("new password: %d %s", status, body)
	}
}
