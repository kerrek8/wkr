package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vniro/web-mvp/backend/internal/dto"
)

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var input dto.LoginRequest
	if err := decodeJSON(r, &input); err != nil || !input.Valid() {
		writeError(w, http.StatusBadRequest, "invalid_request", "Укажите логин и пароль")
		return
	}

	user, err := s.sessions.Authenticate(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "Не удалось создать сессию")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	err = s.sessions.Create(r.Context(), user.ID, hashToken(token), expiresAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "Не удалось сохранить сессию")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "vniro_session", Value: token, Path: "/", HttpOnly: true, Secure: s.secureCookie, SameSite: http.SameSiteLaxMode, Expires: expiresAt, MaxAge: int(s.sessionTTL.Seconds())})
	writeJSON(w, http.StatusOK, dto.LoginResponse{User: user, ExpiresAt: expiresAt})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("vniro_session"); err == nil {
		_ = s.sessions.Delete(r.Context(), hashToken(cookie.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "vniro_session", Value: "", Path: "/", HttpOnly: true, Secure: s.secureCookie, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userFromContext(r))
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
