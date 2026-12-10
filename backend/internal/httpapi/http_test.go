package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/service"
	"github.com/vniro/web-mvp/backend/internal/store"
)

type rejectingQueries struct{}

func (rejectingQueries) CreateSession(context.Context, store.CreateSessionParams) (int64, error) {
	return 0, errors.New("unexpected session write")
}
func (rejectingQueries) DeleteSession(context.Context, string) error { return nil }
func (rejectingQueries) GetUserBySessionToken(context.Context, string) (store.GetUserBySessionTokenRow, error) {
	return store.GetUserBySessionTokenRow{}, pgx.ErrNoRows
}
func (rejectingQueries) GetUserForLogin(context.Context, string) (store.GetUserForLoginRow, error) {
	return store.GetUserForLoginRow{}, pgx.ErrNoRows
}
func (rejectingQueries) TouchSession(context.Context, string) error { return nil }

func TestHealthAndCorrelationResponse(t *testing.T) {
	handler := NewHandler(nil, config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", http.NoBody)
	req.Header.Set("X-Correlation-ID", "scenario-42")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Header().Get("X-Correlation-ID") != "scenario-42" {
		t.Fatalf("status=%d correlation=%q", res.Code, res.Header().Get("X-Correlation-ID"))
	}
	if body := res.Body.String(); !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("body=%s", body)
	}
}

func TestLoginRejectsMalformedRequestWithoutDatabaseAccess(t *testing.T) {
	s := &server{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":" ","password":""}`))
	res := httptest.NewRecorder()
	s.login(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"code":"invalid_request"`) {
		t.Fatalf("body=%s", res.Body.String())
	}
}

func TestSessionMiddlewareReturnsUnauthorizedWithoutToken(t *testing.T) {
	s := &server{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := s.requireUser(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("protected handler should not run")
	}))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", http.NoBody))
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestSummaryRouteIsRegisteredAndProtected(t *testing.T) {
	handler := NewHandler(nil, config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/summaries", http.NoBody)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

type authenticatedQueries struct{}

func (authenticatedQueries) CreateSession(context.Context, store.CreateSessionParams) (int64, error) {
	return 1, nil
}
func (authenticatedQueries) DeleteSession(context.Context, string) error { return nil }
func (authenticatedQueries) GetUserForLogin(context.Context, string) (store.GetUserForLoginRow, error) {
	return store.GetUserForLoginRow{}, pgx.ErrNoRows
}
func (authenticatedQueries) GetUserBySessionToken(context.Context, string) (store.GetUserBySessionTokenRow, error) {
	return store.GetUserBySessionTokenRow{ID: 11, DepartmentID: 4, FullName: "Researcher", Login: "researcher", Role: "researcher"}, nil
}
func (authenticatedQueries) TouchSession(context.Context, string) error { return nil }

func TestBearerSessionAuthenticationAndContextRole(t *testing.T) {
	s := &server{sessions: service.NewSessionService(authenticatedQueries{})}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", http.NoBody)
	request.Header.Set("Authorization", "Bearer raw-token")
	user, err := s.userFromRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != 11 || user.Role != "researcher" {
		t.Fatalf("user=%+v", user)
	}

	request = request.WithContext(context.WithValue(request.Context(), userContextKey, user))
	if !s.hasRole(request, "admin", "researcher") || s.hasRole(request, "admin") {
		t.Fatalf("role checks failed for %+v", user)
	}
}

func TestLogoutClearsSessionCookie(t *testing.T) {
	s := &server{sessions: service.NewSessionService(rejectingQueries{}), secureCookie: true}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/auth/logout", http.NoBody)
	request.AddCookie(&http.Cookie{Name: "vniro_session", Value: "token"})
	res := httptest.NewRecorder()
	s.logout(res, request)
	if res.Code != http.StatusOK || !strings.Contains(res.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("status=%d cookie=%q", res.Code, res.Header().Get("Set-Cookie"))
	}
	if !strings.Contains(res.Body.String(), `"status":"logged_out"`) {
		t.Fatalf("body=%s", res.Body.String())
	}
}

func TestDecodeJSONRejectsMalformedAndUnknownFields(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	for _, body := range []string{`{"name":`, `{"name":"ok","extra":true}`} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
		if err := decodeJSON(request, &payload{}); err == nil {
			t.Fatalf("decodeJSON accepted %q", body)
		}
	}
}

func TestHashTokenIsDeterministicWithoutLeakingToken(t *testing.T) {
	first := hashToken("secret-token")
	if first == "" || first == "secret-token" || first != hashToken("secret-token") {
		t.Fatalf("unexpected token hash %q", first)
	}
	if first == hashToken("other-token") {
		t.Fatal("different tokens produced the same hash")
	}
}

func TestErrorResponseHasStableJSONContentType(t *testing.T) {
	res := httptest.NewRecorder()
	writeError(res, http.StatusConflict, "conflict", "already exists")
	if res.Code != http.StatusConflict || res.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("status=%d content-type=%q", res.Code, res.Header().Get("Content-Type"))
	}
	if !strings.Contains(res.Body.String(), `"code":"conflict"`) || !strings.Contains(res.Body.String(), `"message":"already exists"`) {
		t.Fatalf("body=%s", res.Body.String())
	}
}
