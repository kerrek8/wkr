package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/service"
	"github.com/vniro/web-mvp/backend/internal/store"
)

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var input dto.LoginRequest
	if err := decodeJSON(r, &input); err != nil || !input.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request", "Укажите логин и пароль")
		return
	}

	user, passwordHash, err := s.sessions.Authenticate(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
		return
	}

	tokenBytes := make([]byte, 32)
	if _, randomErr := rand.Read(tokenBytes); randomErr != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "Не удалось создать сессию")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	err = s.sessions.Create(r.Context(), user.ID, passwordHash, hashToken(token), expiresAt)
	if errors.Is(err, service.ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "Не удалось сохранить сессию")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "login", "sessions", strconv.Itoa(user.ID), map[string]any{"expires_at": expiresAt}); auditErr != nil {
		if deleteErr := s.sessions.Delete(r.Context(), hashToken(token)); deleteErr != nil {
			s.logger.Error("revoking session after login audit failure", "error", deleteErr)
		}
		writeError(w, http.StatusInternalServerError, "audit_error", "Не удалось записать вход в журнал")
		return
	}
	//nolint:gosec // Secure is configurable to support local HTTP deployments.
	http.SetCookie(w, &http.Cookie{Name: "vniro_session", Value: token, Path: "/", HttpOnly: true, Secure: s.secureCookie, SameSite: http.SameSiteLaxMode, Expires: expiresAt, MaxAge: int(s.sessionTTL.Seconds())})
	writeJSON(w, http.StatusOK, dto.LoginResponse{User: user, ExpiresAt: expiresAt})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	//nolint:gosec // Cookie deletion must use the same Secure setting as creation.
	http.SetCookie(w, &http.Cookie{Name: "vniro_session", Value: "", Path: "/", HttpOnly: true, Secure: s.secureCookie, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	if cookie, err := r.Cookie("vniro_session"); err == nil {
		user, userErr := s.userFromRequest(r)
		if deleteErr := s.sessions.Delete(r.Context(), hashToken(cookie.Value)); deleteErr != nil {
			writeError(w, http.StatusInternalServerError, "session_error", "Не удалось завершить сессию")
			return
		}
		if userErr == nil {
			if auditErr := s.audit(r.Context(), user.ID, "logout", "sessions", strconv.Itoa(user.ID), nil); auditErr != nil {
				writeError(w, http.StatusInternalServerError, "audit_error", "Не удалось записать выход в журнал")
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userFromContext(r))
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &input); err != nil || input.CurrentPassword == "" || len(input.NewPassword) < 12 || len(input.NewPassword) > 72 {
		writeError(w, 400, "invalid_password", "Новый пароль должен содержать от 12 до 72 байт")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer func(ctx context.Context) {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			s.logger.Error("failed to roll back password change", "error", rollbackErr)
		}
	}(r.Context())
	queries := s.store.WithTx(tx)
	user := userFromContext(r)
	currentHash, err := queries.GetPasswordForUpdate(r.Context(), int32Value(user.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 401, "invalid_credentials", "Неверный текущий пароль")
		return
	}
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить пользователя")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(input.CurrentPassword)) != nil {
		writeError(w, 401, "invalid_credentials", "Неверный текущий пароль")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, 500, "hash_error", "Не удалось защитить пароль")
		return
	}
	if err := queries.UpdateUserPassword(r.Context(), store.UpdateUserPasswordParams{ID: int32Value(user.ID), PasswordHash: string(hash)}); err != nil {
		writeError(w, 500, "database_error", "Не удалось изменить пароль")
		return
	}
	if err := queries.DeleteUserSessions(r.Context(), int32Value(user.ID)); err != nil {
		writeError(w, 500, "database_error", "Не удалось отозвать сессии")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить операцию")
		return
	}
	if auditErr := s.audit(r.Context(), user.ID, "change_password", "users", strconv.Itoa(user.ID), nil); auditErr != nil {
		s.logger.Error("failed to record password change audit", "error", auditErr)
	}
	//nolint:gosec // Cookie deletion must use the same Secure setting as creation.
	http.SetCookie(w, &http.Cookie{Name: "vniro_session", Value: "", Path: "/", HttpOnly: true, Secure: s.secureCookie, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	writeJSON(w, 200, map[string]string{"status": "password_changed"})
}

func (s *server) userFromRequest(r *http.Request) (currentUser, error) {
	token := ""
	if cookie, err := r.Cookie("vniro_session"); err == nil {
		token = cookie.Value
	}
	if token == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if token == "" {
		return currentUser{}, pgx.ErrNoRows
	}
	user, err := s.sessions.Resolve(r.Context(), hashToken(token))
	if err != nil {
		return currentUser{}, err
	}
	return user, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
