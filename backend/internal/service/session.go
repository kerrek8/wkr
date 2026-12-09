package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

// ErrInvalidCredentials indicates invalid credentials or an invalid session.
var ErrInvalidCredentials = errors.New("invalid credentials")

// SessionStore provides persistence operations for sessions and users.
type SessionStore interface {
	CreateSession(context.Context, store.CreateSessionParams) (int64, error)
	DeleteSession(context.Context, string) error
	GetUserBySessionToken(context.Context, string) (store.GetUserBySessionTokenRow, error)
	GetUserForLogin(context.Context, string) (store.GetUserForLoginRow, error)
	TouchSession(context.Context, string) error
}

// SessionService manages authentication and sessions.
type SessionService struct {
	queries SessionStore
}

// NewSessionService constructs a session service.
func NewSessionService(queries SessionStore) *SessionService {
	return &SessionService{queries: queries}
}

// Authenticate checks the supplied credentials.
//
//nolint:unparam // The password hash binds session creation to the authenticated credentials.
func (s *SessionService) Authenticate(ctx context.Context, request dto.LoginRequest) (dto.UserResponse, string, error) {
	row, err := s.queries.GetUserForLogin(ctx, strings.TrimSpace(request.Login))
	if err != nil || bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(request.Password)) != nil {
		return dto.UserResponse{}, "", ErrInvalidCredentials
	}
	return dto.UserResponse{
		ID: int(row.ID), DepartmentID: int(row.DepartmentID), FullName: row.FullName,
		Login: row.Login, Role: row.Role,
	}, row.PasswordHash, nil
}

// Resolve finds the user associated with a session token.
func (s *SessionService) Resolve(ctx context.Context, tokenHash string) (dto.UserResponse, error) {
	row, err := s.queries.GetUserBySessionToken(ctx, tokenHash)
	if err != nil {
		return dto.UserResponse{}, err
	}
	if touchErr := s.queries.TouchSession(ctx, tokenHash); touchErr != nil {
		slog.Warn("touch session", "error", touchErr)
	}
	return dto.UserResponse{
		ID: int(row.ID), DepartmentID: int(row.DepartmentID), FullName: row.FullName,
		Login: row.Login, Role: row.Role,
	}, nil
}

// Create records a session for the given user.
func (s *SessionService) Create(ctx context.Context, userID int, passwordHash, tokenHash string, expiresAt time.Time) error {
	if userID < math.MinInt32 || userID > math.MaxInt32 {
		return ErrInvalidCredentials
	}
	count, err := s.queries.CreateSession(ctx, store.CreateSessionParams{
		UserID: int32(userID), PasswordHash: passwordHash, TokenHash: tokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrInvalidCredentials
	}
	return nil
}

// Delete removes a session.
func (s *SessionService) Delete(ctx context.Context, tokenHash string) error {
	return s.queries.DeleteSession(ctx, tokenHash)
}
