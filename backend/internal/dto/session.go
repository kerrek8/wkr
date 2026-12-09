package dto

import (
	"strings"
	"time"
)

// LoginRequest contains credentials submitted at login.
type LoginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// UserResponse describes an authenticated user.
type UserResponse struct {
	ID           int    `json:"id"`
	DepartmentID int    `json:"department_id"`
	Role         string `json:"role"`
	FullName     string `json:"full_name"`
	Login        string `json:"login"`
}

// LoginResponse contains the authenticated user and session expiry.
type LoginResponse struct {
	User      UserResponse `json:"user"`
	ExpiresAt time.Time    `json:"expires_at"`
}

// Valid reports whether both credentials are present.
func (r LoginRequest) Valid() bool { return strings.TrimSpace(r.Login) != "" && r.Password != "" }
