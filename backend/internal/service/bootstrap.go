// Package service implements application services.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// ErrBootstrapNotEmpty indicates that a user already exists.
var ErrBootstrapNotEmpty = errors.New("initial administrator requires an empty user table")

// BootstrapFirstAdmin creates the first administrator only while no users exist.
func BootstrapFirstAdmin(ctx context.Context, db *pgxpool.Pool, login, fullName string, departmentID int32, password string) error {
	login, fullName = strings.TrimSpace(login), strings.TrimSpace(fullName)
	if login == "" || utf8.RuneCountInString(login) > 100 || fullName == "" || utf8.RuneCountInString(fullName) > 200 || departmentID < 1 || len(password) < 12 || len(password) > 72 {
		return errors.New("invalid administrator details or password length (12–72 bytes required)")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash administrator password: %w", err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			slog.Warn("rollback administrator bootstrap", "error", rollbackErr)
		}
	}()
	if _, err = tx.Exec(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var exists bool
	if scanErr := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); scanErr != nil {
		return scanErr
	}
	if exists {
		return ErrBootstrapNotEmpty
	}
	command, err := tx.Exec(ctx, `INSERT INTO users (department_id, role_id, full_name, login, password_hash)
SELECT d.id, r.id, $2, $3, $4 FROM departments d CROSS JOIN roles r WHERE d.id = $1 AND r.code = 'admin'`, departmentID, fullName, login, string(hash))
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return errors.New("department or administrator role not found")
	}
	return tx.Commit(ctx)
}
