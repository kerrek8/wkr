package dto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLoginRequestValidationTrimsLogin(t *testing.T) {
	cases := []struct {
		name    string
		request LoginRequest
		valid   bool
	}{
		{"valid", LoginRequest{Login: " researcher ", Password: "secret"}, true},
		{"blank login", LoginRequest{Login: "  ", Password: "secret"}, false},
		{"blank password", LoginRequest{Login: "researcher"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.request.Valid(); got != tc.valid {
				t.Fatalf("Valid() = %v, want %v", got, tc.valid)
			}
		})
	}
}

func TestLoginResponsePreservesRESTJSONShape(t *testing.T) {
	expires := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	payload, err := json.Marshal(LoginResponse{
		User:      UserResponse{ID: 7, DepartmentID: 4, Role: "researcher", FullName: "Иван", Login: "ivan"},
		ExpiresAt: expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"department_id":4`, `"full_name":"Иван"`, `"expires_at":"2026-01-02T03:04:05Z"`} {
		if !strings.Contains(string(payload), field) {
			t.Fatalf("JSON %s does not contain %s", payload, field)
		}
	}
}
