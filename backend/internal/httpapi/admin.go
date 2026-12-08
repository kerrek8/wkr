package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/vniro/web-mvp/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func (s *server) summaries(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	rows, err := s.store.ListCardSummaries(r.Context(), store.ListCardSummariesParams{
		Role:         user.Role,
		UserID:       int32(user.ID),
		DepartmentID: int32(user.DepartmentID),
	})
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить сводку")
		return
	}
	statuses := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		statuses = append(statuses, map[string]any{
			"status":      row.Status,
			"status_name": row.StatusName,
			"count":       row.CardCount,
		})
	}
	writeJSON(w, 200, map[string]any{"cards_by_status": statuses})
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	rows, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить пользователей")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{
			"id":            row.ID,
			"login":         row.Login,
			"full_name":     row.FullName,
			"position":      row.Position,
			"is_active":     row.IsActive,
			"department_id": row.DepartmentID,
			"department":    row.Department,
			"role":          row.Role,
			"role_name":     row.RoleName,
		})
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	var input struct {
		DepartmentID int    `json:"department_id"`
		RoleCode     string `json:"role_code"`
		FullName     string `json:"full_name"`
		Position     string `json:"position"`
		Login        string `json:"login"`
		Password     string `json:"password"`
	}
	if err := decodeJSON(r, &input); err != nil || input.DepartmentID < 1 || strings.TrimSpace(input.RoleCode) == "" || strings.TrimSpace(input.FullName) == "" || strings.TrimSpace(input.Login) == "" || len(input.Password) < 10 {
		writeError(w, 400, "invalid_user", "Заполните данные пользователя; пароль минимум 10 символов")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, 500, "hash_error", "Не удалось защитить пароль")
		return
	}
	id, err := s.store.CreateUser(r.Context(), store.CreateUserParams{
		DepartmentID: int32(input.DepartmentID),
		RoleCode:     input.RoleCode,
		FullName:     input.FullName,
		Position:     input.Position,
		Login:        input.Login,
		PasswordHash: string(hash),
	})
	if err != nil {
		writeError(w, 400, "invalid_user", "Пользователь не создан: проверьте логин, роль и подразделение")
		return
	}
	_ = s.audit(r.Context(), userFromContext(r).ID, "create", "users", strconv.Itoa(int(id)), nil, map[string]any{"login": input.Login, "role": input.RoleCode})
	writeJSON(w, 201, map[string]int{"id": int(id)})
}
