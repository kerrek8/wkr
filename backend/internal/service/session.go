package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type SessionStore interface {
	CreateSession(context.Context, store.CreateSessionParams) error
	DeleteSession(context.Context, string) error
	GetUserBySessionToken(context.Context, string) (store.GetUserBySessionTokenRow, error)
	GetUserForLogin(context.Context, string) (store.GetUserForLoginRow, error)
	TouchSession(context.Context, string) error
}

type SessionService struct {
	queries SessionStore
}

func NewSessionService(queries SessionStore) *SessionService {
	return &SessionService{queries: queries}
}

func (s *SessionService) Authenticate(ctx context.Context, request dto.LoginRequest) (dto.UserResponse, error) {
	row, err := s.queries.GetUserForLogin(ctx, strings.TrimSpace(request.Login))
	if err != nil || bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(request.Password)) != nil {
		return dto.UserResponse{}, ErrInvalidCredentials
	}
	return dto.UserResponse{
		ID: int(row.ID), DepartmentID: int(row.DepartmentID), FullName: row.FullName,
		Login: row.Login, Role: row.Role,
	}, nil
}

func (s *SessionService) Resolve(ctx context.Context, tokenHash string) (dto.UserResponse, error) {
	row, err := s.queries.GetUserBySessionToken(ctx, tokenHash)
	if err != nil {
		return dto.UserResponse{}, err
	}
	_ = s.queries.TouchSession(ctx, tokenHash)
	return dto.UserResponse{
		ID: int(row.ID), DepartmentID: int(row.DepartmentID), FullName: row.FullName,
		Login: row.Login, Role: row.Role,
	}, nil
}

func (s *SessionService) Create(ctx context.Context, userID int, tokenHash string, expiresAt time.Time) error {
	return s.queries.CreateSession(ctx, store.CreateSessionParams{
		UserID: int32(userID), TokenHash: tokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
}

func (s *SessionService) Delete(ctx context.Context, tokenHash string) error {
	return s.queries.DeleteSession(ctx, tokenHash)
}
