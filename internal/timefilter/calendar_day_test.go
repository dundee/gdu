package timefilter

import (
	"strings"
	"testing"
	"time"
)

func TestCalendarDateAcrossMidnightDST(t *testing.T) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	// On 2018-11-04, clocks advanced from 23:59 to 01:00 at the date change.
	for _, tc := range []struct {
		name, since, until, mtime string
		want                      bool
	}{
		{"since rejects preceding evening", "2018-11-04", "", "2018-11-03T23:30:00-03:00", false},
		{"since includes first minute", "2018-11-04", "", "2018-11-04T01:00:00-02:00", true},
		{"until includes last half-hour", "", "2018-11-03", "2018-11-03T23:30:00-03:00", true},
		{"until rejects first minute of next date", "", "2018-11-03", "2018-11-04T01:00:00-02:00", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mtime, err := time.Parse(time.RFC3339, tc.mtime)
			if err != nil {
				t.Fatal(err)
			}
			filter, err := NewTimeFilter(tc.since, tc.until, "", "", mtime)
			if err != nil {
				t.Fatal(err)
			}
			if got := filter.IncludeByTimeFilter(mtime, loc); got != tc.want {
				t.Errorf("IncludeByTimeFilter(%s) = %v, want %v", tc.mtime, got, tc.want)
			}
			if tc.since != "" && !strings.Contains(filter.FormatForDisplay(loc), "since="+tc.since+" (date-only)") {
				t.Errorf("unexpected status: %q", filter.FormatForDisplay(loc))
			}
		})
	}
}
