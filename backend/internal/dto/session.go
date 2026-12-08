package dto

import (
	"strings"
	"time"
)

type LoginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type UserResponse struct {
	ID           int    `json:"id"`
	DepartmentID int    `json:"department_id"`
	Role         string `json:"role"`
	FullName     string `json:"full_name"`
	Login        string `json:"login"`
}

type LoginResponse struct {
	User      UserResponse `json:"user"`
	ExpiresAt time.Time    `json:"expires_at"`
}

func (r LoginRequest) Valid() bool { return strings.TrimSpace(r.Login) != "" && r.Password != "" }
