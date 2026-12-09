// Package httpapi provides the application's HTTP API.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/vniro/web-mvp/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func (s *server) summaries(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	filters := r.URL.Query()
	ids, ok := parseRegistryFilters(w, r)
	if !ok {
		return
	}
	rows, err := s.store.ListCardSummaries(r.Context(), store.ListCardSummariesParams{
		Role:               user.Role,
		UserID:             int32Value(user.ID),
		DepartmentID:       int32Value(user.DepartmentID),
		Status:             strings.TrimSpace(filters.Get("status")),
		Search:             strings.TrimSpace(filters.Get("q")),
		DateFrom:           strings.TrimSpace(filters.Get("date_from")),
		DateTo:             strings.TrimSpace(filters.Get("date_to")),
		WaterBodyID:        ids.WaterBodyID,
		ZoneID:             ids.ZoneID,
		FishSpeciesID:      ids.FishSpeciesID,
		FilterDepartmentID: ids.DepartmentID,
		ExecutorID:         ids.ExecutorID,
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
	if err := decodeJSON(r, &input); err != nil || input.DepartmentID < 1 || input.DepartmentID >= 1<<31 || strings.TrimSpace(input.RoleCode) == "" || strings.TrimSpace(input.FullName) == "" || strings.TrimSpace(input.Login) == "" || len(input.Password) < 12 || len(input.Password) > 72 {
		writeError(w, 400, "invalid_user", "Заполните данные пользователя; пароль должен содержать от 12 до 72 байт")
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
	if auditErr := s.audit(r.Context(), userFromContext(r).ID, "create", "users", strconv.Itoa(int(id)), map[string]any{"login": input.Login, "role": input.RoleCode}); auditErr != nil {
		s.logger.Error("failed to record user creation audit", "error", auditErr)
	}
	writeJSON(w, 201, map[string]int{"id": int(id)})
}

func (s *server) deactivateUser(w http.ResponseWriter, r *http.Request) {
	if !s.hasRole(r, "admin") {
		writeError(w, 403, "forbidden", "Требуется роль администратора")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 32)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid_id", "Некорректный идентификатор пользователя")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось начать операцию")
		return
	}
	defer func(ctx context.Context) {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			s.logger.Error("failed to roll back user deactivation", "error", rollbackErr)
		}
	}(r.Context())
	queries := s.store.WithTx(tx)
	if lockErr := queries.LockUsersForAdministration(r.Context()); lockErr != nil {
		writeError(w, 500, "database_error", "Не удалось заблокировать пользователей")
		return
	}
	actor, err := queries.UserForDeactivation(r.Context(), int32Value(userFromContext(r).ID))
	if err != nil || !actor.IsActive || actor.Role != "admin" {
		writeError(w, 403, "forbidden", "Требуется активная учётная запись администратора")
		return
	}
	target, err := queries.UserForDeactivation(r.Context(), int32(id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "not_found", "Пользователь не найден")
		return
	}
	if err != nil {
		writeError(w, 500, "database_error", "Не удалось получить пользователя")
		return
	}
	if target.IsActive && target.Role == "admin" {
		count, err := queries.CountActiveAdministrators(r.Context())
		if err != nil {
			writeError(w, 500, "database_error", "Не удалось проверить администраторов")
			return
		}
		if count <= 1 {
			writeError(w, 409, "last_admin", "Нельзя отключить последнего администратора")
			return
		}
	}
	if err := queries.DeactivateUser(r.Context(), int32(id)); err != nil {
		writeError(w, 500, "database_error", "Не удалось отключить пользователя")
		return
	}
	if err := queries.DeleteUserSessions(r.Context(), int32(id)); err != nil {
		writeError(w, 500, "database_error", "Не удалось отозвать сессии")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "database_error", "Не удалось завершить операцию")
		return
	}
	if auditErr := s.audit(r.Context(), userFromContext(r).ID, "deactivate", "users", strconv.FormatInt(id, 10), nil); auditErr != nil {
		s.logger.Error("failed to record user deactivation audit", "error", auditErr)
	}
	writeJSON(w, 200, map[string]string{"status": "deactivated"})
}
