package timefilter

import (
	"testing"
	"time"
)

func TestParseSince(t *testing.T) {
	// Use America/Vancouver timezone for testing (UTC-7 or UTC-8 depending on DST)
	loc, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatalf("Failed to load timezone: %v", err)
	}

	tests := []struct {
		name        string
		input       string
		expectError bool
		expectType  string // "instant", "dateOnly", or "empty"
	}{
		{
			name:        "empty string",
			input:       "",
			expectError: false,
			expectType:  "empty",
		},
		{
			name:        "RFC3339 with timezone",
			input:       "2025-08-11T01:00:00-07:00",
			expectError: false,
			expectType:  "instant",
		},
		{
			name:        "RFC3339 UTC",
			input:       "2025-08-11T08:00:00Z",
			expectError: false,
			expectType:  "instant",
		},
		{
			name:        "RFC3339 with nanoseconds",
			input:       "2025-08-11T01:00:00.123456789-07:00",
			expectError: false,
			expectType:  "instant",
		},
		{
			name:        "date only YYYY-MM-DD",
			input:       "2025-08-11",
			expectError: false,
			expectType:  "dateOnly",
		},
		{
			name:        "invalid format",
			input:       "2025/08/11",
			expectError: true,
			expectType:  "",
		},
		{
			name:        "invalid date",
			input:       "2025-13-01",
			expectError: true,
			expectType:  "",
		},
		{
			name:        "too short date",
			input:       "2025-8-1",
			expectError: true,
			expectType:  "",
		},
		{
			name:        "too long date",
			input:       "2025-08-011",
			expectError: true,
			expectType:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseTimeValue(tt.input, loc)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected error but got none")
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			switch tt.expectType {
			case "empty":
				if !result.IsEmpty() {
					t.Errorf("Expected empty result")
				}
			case "instant":
				if result.instant == nil {
					t.Errorf("Expected instant to be set")
				}
				if result.dateOnly != nil {
					t.Errorf("Expected dateOnly to be nil")
				}
			case "dateOnly":
				if result.dateOnly == nil {
					t.Errorf("Expected dateOnly to be set")
				}
				if result.instant != nil {
					t.Errorf("Expected instant to be nil")
				}
			}
		})
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expected    time.Duration
		expectError bool
	}{
		{
			name:        "empty string",
			input:       "",
			expectError: true,
		},
		{
			name:     "seconds",
			input:    "30s",
			expected: 30 * time.Second,
		},
		{
			name:     "minutes",
			input:    "45m",
			expected: 45 * time.Minute,
		},
		{
			name:     "hours",
			input:    "2h",
			expected: 2 * time.Hour,
		},
		{
			name:     "days",
			input:    "7d",
			expected: 7 * 24 * time.Hour,
		},
		{
			name:     "weeks",
			input:    "2w",
			expected: 2 * 7 * 24 * time.Hour,
		},
		{
			name:     "months",
			input:    "3mo",
			expected: 3 * 30 * 24 * time.Hour,
		},
		{
			name:     "years",
			input:    "1y",
			expected: 365 * 24 * time.Hour,
		},
		{
			name:     "largest whole-second duration",
			input:    "106751d23h47m16s",
			expected: 9223372036 * time.Second,
		},
		{
			name:        "unit multiplication overflows",
			input:       "293y",
			expectError: true,
		},
		{
			name:        "sum overflows",
			input:       "106751d23h47m17s",
			expectError: true,
		},
		{
			name:     "combined hours and minutes",
			input:    "2h30m",
			expected: 2*time.Hour + 30*time.Minute,
		},
		{
			name:     "combined with spaces",
			input:    "2 h 30 m",
			expected: 2*time.Hour + 30*time.Minute,
		},
		{
			name:     "complex combination",
			input:    "1y2mo3w4d5h6m7s",
			expected: 365*24*time.Hour + 2*30*24*time.Hour + 3*7*24*time.Hour + 4*24*time.Hour + 5*time.Hour + 6*time.Minute + 7*time.Second,
		},
		{
			name:     "uppercase",
			input:    "2H30M",
			expected: 2*time.Hour + 30*time.Minute,
		},
		{
			name:        "invalid format",
			input:       "2x",
			expectError: true,
		},
		{
			name:        "no number",
			input:       "h",
			expectError: true,
		},
		{
			name:        "partial match",
			input:       "2h30",
			expectError: true,
		},
		{
			name:        "invalid number",
			input:       "abch",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseDuration(tt.input)

			if tt.expectError {
				if err == nil {
					t.Errorf("expected an error for %q, got duration %v", tt.input, result)
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}
