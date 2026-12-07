package index

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var recentSpan = regexp.MustCompile(`^(\d+)([dw])$`)

// ChangedSince turns a --changed value into the moment from which on a note
// counts as changed, for Options.Since: "today" is since midnight, "3d" the
// last three days counting today (so "1d" is today), "2w" the last two weeks
// counting today, and a year, month or day such as 2026, 2026-12 or
// 2026-12-01 is since the start of it. Days begin at midnight local time.
func ChangedSince(s string, now time.Time) (time.Time, error) {
	now = now.Local()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if s == "today" {
		return midnight, nil
	}
	if m := recentSpan.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 || n > 100000 {
			return time.Time{}, fmt.Errorf("%q: give at least one day or week, such as 1d or 2w", s)
		}
		if m[2] == "w" {
			n *= 7
		}
		return midnight.AddDate(0, 0, -(n - 1)), nil
	}
	first, _, err := dateSpan(s)
	if err != nil || s == "" {
		return time.Time{}, fmt.Errorf("%q is not a time; use today, a number of days or weeks such as 3d or 2w, or a date such as 2026-12-01", s)
	}
	t, _ := time.ParseInLocation(dateLayout, first, time.Local)
	return t, nil
}
