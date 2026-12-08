package service

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/store"
)

type sessionStoreFake struct {
	login   store.GetUserForLoginRow
	session store.GetUserBySessionTokenRow
	touched bool
}

func (f *sessionStoreFake) CreateSession(context.Context, store.CreateSessionParams) (int64, error) {
	return 1, nil
}
func (f *sessionStoreFake) DeleteSession(context.Context, string) error { return nil }
func (f *sessionStoreFake) GetUserBySessionToken(context.Context, string) (store.GetUserBySessionTokenRow, error) {
	if f.session.ID == 0 {
		return store.GetUserBySessionTokenRow{}, pgx.ErrNoRows
	}
	return f.session, nil
}
func (f *sessionStoreFake) GetUserForLogin(context.Context, string) (store.GetUserForLoginRow, error) {
	if f.login.ID == 0 {
		return store.GetUserForLoginRow{}, pgx.ErrNoRows
	}
	return f.login, nil
}
func (f *sessionStoreFake) TouchSession(context.Context, string) error { f.touched = true; return nil }

func TestAuthenticateMapsGeneratedRowToDTO(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	fake := &sessionStoreFake{login: store.GetUserForLoginRow{
		ID: 9, DepartmentID: 3, FullName: "Researcher", Login: "researcher",
		PasswordHash: string(hash), Role: "researcher",
	}}
	user, _, err := NewSessionService(fake).Authenticate(context.Background(), dto.LoginRequest{Login: " researcher ", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != 9 || user.DepartmentID != 3 || user.Role != "researcher" {
		t.Fatalf("user=%+v", user)
	}
}

func TestAuthenticateRejectsWrongPassword(t *testing.T) {
	fake := &sessionStoreFake{login: store.GetUserForLoginRow{ID: 9, PasswordHash: "not-a-bcrypt-hash"}}
	_, _, err := NewSessionService(fake).Authenticate(context.Background(), dto.LoginRequest{Login: "researcher", Password: "wrong"})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err=%v", err)
	}
}

func TestResolveTouchesLiveSession(t *testing.T) {
	fake := &sessionStoreFake{session: store.GetUserBySessionTokenRow{ID: 12, DepartmentID: 8, FullName: "Lab", Login: "lab", Role: "lab_manager"}}
	user, err := NewSessionService(fake).Resolve(context.Background(), "hash")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != 12 || !fake.touched {
		t.Fatalf("user=%+v touched=%v", user, fake.touched)
	}
}
