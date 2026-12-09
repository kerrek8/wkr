package httpapi

import "testing"

func TestValidDuplicateDate(t *testing.T) {
	for _, value := range []string{"", "2024-02-29", "2000-01-01"} {
		if !validDuplicateDate(value) {
			t.Errorf("validDuplicateDate(%q) = false", value)
		}
	}
	for _, value := range []string{"2025-02-29", "2024-2-9", "09/02/2024", "2024-13-01"} {
		if validDuplicateDate(value) {
			t.Errorf("validDuplicateDate(%q) = true", value)
		}
	}
}

func TestValidDateRange(t *testing.T) {
	tests := []struct {
		name, start, end string
		want             bool
	}{
		{name: "both dates absent", want: true},
		{name: "one endpoint absent", start: "2025-01-02", want: true},
		{name: "ordered interval", start: "2025-01-02", end: "2025-01-03", want: true},
		{name: "same day", start: "2025-01-02", end: "2025-01-02", want: true},
		{name: "reversed interval", start: "2025-01-03", end: "2025-01-02", want: false},
		{name: "invalid date", start: "2025-02-29", end: "2025-03-01", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validDateRange(tt.start, tt.end); got != tt.want {
				t.Errorf("validDateRange(%q, %q) = %t, want %t", tt.start, tt.end, got, tt.want)
			}
		})
	}
}
