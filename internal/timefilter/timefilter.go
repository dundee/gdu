package timefilter

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// durationPartRE matches number+unit pairs (mo must come before m to avoid greedy matching).
var durationPartRE = regexp.MustCompile(`(\d+)(mo|s|m|h|d|w|y)`)

// TimeBound represents a parsed time filter value that can be either an instant or a date-only value
type TimeBound struct {
	instant  *time.Time // absolute instant (UTC)
	dateOnly *time.Time // at local midnight; only YYYY-MM-DD will set this
}

// IsEmpty returns true if the TimeBound has no filter criteria
func (tb TimeBound) IsEmpty() bool {
	return tb.instant == nil && tb.dateOnly == nil
}

// TimeFilter represents multiple time filtering criteria
type TimeFilter struct {
	since []*TimeBound
	until []*TimeBound
}

// NewTimeFilter creates a new TimeFilter with the given parameters
func NewTimeFilter(since, until, maxAge, minAge string, now time.Time, loc *time.Location) (*TimeFilter, error) {
	tf := &TimeFilter{}

	// Parse since
	if since != "" {
		sinceBound, err := parseTimeValue(since, loc)
		if err != nil {
			return nil, fmt.Errorf("invalid --since value: %w", err)
		}
		if !sinceBound.IsEmpty() {
			tf.since = append(tf.since, &sinceBound)
		}
	}

	// Parse until
	if until != "" {
		untilBound, err := parseTimeValue(until, loc)
		if err != nil {
			return nil, fmt.Errorf("invalid --until value: %w", err)
		}
		if !untilBound.IsEmpty() {
			tf.until = append(tf.until, &untilBound)
		}
	}

	// Parse max-age (convert to since)
	if maxAge != "" {
		duration, err := parseDuration(maxAge)
		if err != nil {
			return nil, fmt.Errorf("invalid --max-age value: %w", err)
		}
		tf.since = append(tf.since, &TimeBound{instant: new(now.Add(-duration).UTC())})
	}

	// Parse min-age (convert to until)
	if minAge != "" {
		duration, err := parseDuration(minAge)
		if err != nil {
			return nil, fmt.Errorf("invalid --min-age value: %w", err)
		}
		tf.until = append(tf.until, &TimeBound{instant: new(now.Add(-duration).UTC())})
	}

	return tf, nil
}

// IncludeByTimeFilter determines if a file should be included based on the complete time filter
func (tf *TimeFilter) IncludeByTimeFilter(mtime time.Time, loc *time.Location) bool {
	// Check since bound
	for _, since := range tf.since {
		if !includeByTimeBound(mtime, *since, loc, false) {
			return false
		}
	}

	// Check until bound
	for _, until := range tf.until {
		if !includeByTimeBound(mtime, *until, loc, true) {
			return false
		}
	}

	return true
}

// IsEmpty returns true if the TimeFilter has no filter criteria
func (tf *TimeFilter) IsEmpty() bool {
	return tf.since == nil && tf.until == nil
}

// FormatForDisplay returns a formatted string showing the active time filters
// This shows what the program actually parsed and is acting on
func (tf *TimeFilter) FormatForDisplay(loc *time.Location) string {
	if tf.IsEmpty() {
		return ""
	}

	var parts []string

	for _, since := range tf.since {
		if since.instant != nil {
			parts = append(parts, "since="+since.instant.In(loc).Format(time.RFC3339))
		} else if since.dateOnly != nil {
			parts = append(parts, "since="+since.dateOnly.Format("2006-01-02")+" (date-only)")
		}
	}

	for _, until := range tf.until {
		if until.instant != nil {
			parts = append(parts, "until="+until.instant.In(loc).Format(time.RFC3339))
		} else if until.dateOnly != nil {
			parts = append(parts, "until="+until.dateOnly.Format("2006-01-02")+" (date-only)")
		}
	}

	if len(parts) == 0 {
		return ""
	}

	return " Filtered by: time=mtime; " + strings.Join(parts, "; ")
}

// includeByTimeBound determines if a file should be included based on its mtime and the time bound
func includeByTimeBound(mtime time.Time, tb TimeBound, loc *time.Location, isUntil bool) bool {
	if tb.instant == nil && tb.dateOnly == nil {
		return true // no filter applied
	}

	if tb.instant != nil {
		if isUntil {
			return !mtime.After(*tb.instant) // inclusive (<=)
		}
		return !mtime.Before(*tb.instant) // inclusive (>=)
	}

	if tb.dateOnly != nil {
		// For date-only comparisons, adjust the bound to cover the whole day.
		boundDate := tb.dateOnly.In(loc)

		if isUntil {
			// For `until`, we want to include the entire day.
			// So the upper bound is the beginning of the *next* day.
			upperBound := time.Date(boundDate.Year(), boundDate.Month(), boundDate.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
			return mtime.Before(upperBound)
		}

		// For `since`, we want to include the entire day.
		// So the lower bound is the beginning of that day.
		lowerBound := time.Date(boundDate.Year(), boundDate.Month(), boundDate.Day(), 0, 0, 0, 0, loc)
		return !mtime.Before(lowerBound) // inclusive (>=)
	}

	return true
}

// parseDuration parses a duration string with support for extended units
// Supports: s, m, h, d (=24h), w (=7d), mo (=30d), y (=365d)
// Examples: "90m", "2h30m", "7d", "6w", "1y2mo"
func parseDuration(input string) (time.Duration, error) {
	if input == "" {
		return 0, fmt.Errorf("empty duration")
	}

	// Remove whitespace and convert to lowercase
	input = strings.ToLower(strings.ReplaceAll(input, " ", ""))

	matches := durationPartRE.FindAllStringSubmatch(input, -1)

	if len(matches) == 0 {
		return 0, fmt.Errorf("invalid duration format %q. Use combinations like 7d, 2h30m, 1y2mo", input)
	}

	// Check if the entire input was consumed by matches
	consumed := 0
	for _, match := range matches {
		consumed += len(match[0])
	}
	if consumed != len(input) {
		return 0, fmt.Errorf("invalid duration format %q. Use combinations like 7d, 2h30m, 1y2mo", input)
	}

	var total time.Duration
	for _, match := range matches {
		value, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid number in duration: %s", match[1])
		}

		unit := match[2]
		var unitDuration time.Duration

		switch unit {
		case "s":
			unitDuration = time.Second
		case "m":
			unitDuration = time.Minute
		case "h":
			unitDuration = time.Hour
		case "d":
			unitDuration = 24 * time.Hour
		case "w":
			unitDuration = 7 * 24 * time.Hour
		case "mo":
			unitDuration = 30 * 24 * time.Hour
		case "y":
			unitDuration = 365 * 24 * time.Hour
		default:
			return 0, fmt.Errorf("unsupported duration unit: %s", unit)
		}

		if time.Duration(value) > (math.MaxInt64-total)/unitDuration {
			return 0, fmt.Errorf("duration %q exceeds the maximum supported duration", input)
		}
		total += time.Duration(value) * unitDuration
	}

	return total, nil
}

// parseTimeValue parses a time value into either a timestamp instant or a date-only value
func parseTimeValue(arg string, loc *time.Location) (TimeBound, error) {
	if arg == "" {
		return TimeBound{}, nil
	}

	// 1) Try RFC3339 instant
	if t, err := time.Parse(time.RFC3339, arg); err == nil {
		return TimeBound{instant: new(t.UTC())}, nil
	}

	// 2) Try strict YYYY-MM-DD
	if len(arg) == 10 {
		if d, err := time.ParseInLocation("2006-01-02", arg, loc); err == nil {
			// dateOnly uses local date; we will compare date parts only
			return TimeBound{dateOnly: &d}, nil
		}
	}

	return TimeBound{}, fmt.Errorf("invalid time value %q. Use RFC3339 timestamp or YYYY-MM-DD", arg)
}
