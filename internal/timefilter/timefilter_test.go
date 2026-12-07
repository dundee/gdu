package timefilter

import (
	"strings"
	"testing"
	"time"
)

func TestTimeBoundIsEmpty(t *testing.T) {
	tests := []struct {
		name     string
		bound    TimeBound
		expected bool
	}{
		{
			name:     "empty bound",
			bound:    TimeBound{},
			expected: true,
		},
		{
			name:     "instant bound",
			bound:    TimeBound{instant: &time.Time{}},
			expected: false,
		},
		{
			name:     "dateOnly bound",
			bound:    TimeBound{dateOnly: &time.Time{}},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.bound.IsEmpty()
			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestNewTimeFilter(t *testing.T) {
	loc, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatalf("Failed to load timezone: %v", err)
	}

	now := time.Date(2025, 8, 11, 12, 0, 0, 0, loc)

	tests := []struct {
		name        string
		since       string
		until       string
		maxAge      string
		minAge      string
		expectError bool
		expectEmpty bool
	}{
		{
			name:        "empty filter",
			expectEmpty: true,
		},
		{
			name:  "since only",
			since: "2025-08-10",
		},
		{
			name:  "until only",
			until: "2025-08-12",
		},
		{
			name:   "max-age only",
			maxAge: "7d",
		},
		{
			name:   "min-age only",
			minAge: "30d",
		},
		{
			name:  "since and until",
			since: "2025-08-01",
			until: "2025-08-15",
		},
		{
			name:   "max-age and min-age",
			maxAge: "7d",
			minAge: "1d",
		},
		{
			name:   "all filters",
			since:  "2025-08-01",
			until:  "2025-08-15",
			maxAge: "30d",
			minAge: "1d",
		},
		{
			name:        "invalid since",
			since:       "invalid",
			expectError: true,
		},
		{
			name:        "invalid until",
			until:       "invalid",
			expectError: true,
		},
		{
			name:        "invalid max-age",
			maxAge:      "invalid",
			expectError: true,
		},
		{
			name:        "invalid min-age",
			minAge:      "invalid",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter, err := NewTimeFilter(tt.since, tt.until, tt.maxAge, tt.minAge, now, loc)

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

			if tt.expectEmpty {
				if !filter.IsEmpty() {
					t.Errorf("Expected empty filter")
				}
			} else {
				if filter.IsEmpty() {
					t.Errorf("Expected non-empty filter")
				}
			}
		})
	}
}

func TestFormatForDisplayUntilDateOnly(t *testing.T) {
	loc, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatalf("Failed to load timezone: %v", err)
	}

	now := time.Date(2025, 8, 11, 12, 0, 0, 0, loc)

	filter, err := NewTimeFilter("", "2026-08-01", "", "", now, loc)
	if err != nil {
		t.Fatalf("Failed to create time filter: %v", err)
	}

	result := filter.FormatForDisplay(loc)
	expected := " Filtered by: time=mtime; until=2026-08-01 (date-only)"
	if result != expected {
		t.Errorf("Expected %q, got %q", expected, result)
	}
	if strings.Contains(result, "; ;") || strings.Contains(result, "until=;") {
		t.Errorf("Result contains stray separator: %q", result)
	}
}

func TestFormatForDisplayUntilInstant(t *testing.T) {
	loc, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatalf("Failed to load timezone: %v", err)
	}

	now := time.Date(2025, 8, 11, 12, 0, 0, 0, loc)

	filter, err := NewTimeFilter("", "2026-08-01T10:00:00Z", "", "", now, loc)
	if err != nil {
		t.Fatalf("Failed to create time filter: %v", err)
	}

	result := filter.FormatForDisplay(time.UTC)
	expected := " Filtered by: time=mtime; until=2026-08-01T10:00:00Z"
	if result != expected {
		t.Errorf("Expected %q, got %q", expected, result)
	}
}
