package index

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"time"
)

const dateLayout = "2006-01-02"

var (
	frontMatterDate = regexp.MustCompile(`^(?i:date)\s*:\s*["']?(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(?:$|[^\d])`)
	fileNameDate    = regexp.MustCompile(`^(\d{4})-?(\d{2})-?(\d{2})(?:$|[^\d])`)
	dateBound       = regexp.MustCompile(`^(\d{4})(?:-(\d{1,2})(?:-(\d{1,2}))?)?$`)
)

// noteDate returns the date of a note as YYYY-MM-DD: the date field of its
// front matter, or else a date at the start of its file name, such as
// 2019-03-12-interview.md or 20190312 interview.md, or else the day it was
// last modified.
func noteDate(rel, text string, modified time.Time) string {
	lines := noteLines(text)
	end := frontMatterEnd(lines)
	for i := 1; i < end; i++ {
		if m := frontMatterDate.FindStringSubmatch(lines[i]); m != nil {
			if d, ok := validDate(m[1], m[2], m[3]); ok {
				return d
			}
			break
		}
	}
	if m := fileNameDate.FindStringSubmatch(path.Base(rel)); m != nil {
		if d, ok := validDate(m[1], m[2], m[3]); ok {
			return d
		}
	}
	return modified.Local().Format(dateLayout)
}

// validDate formats year, month and day as YYYY-MM-DD if they make a real
// date.
func validDate(year, month, day string) (string, bool) {
	y, _ := strconv.Atoi(year)
	m, _ := strconv.Atoi(month)
	d, _ := strconv.Atoi(day)
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return "", false
	}
	return t.Format(dateLayout), true
}

// DateRange turns the bounds of a date span, each a year (2019), a month
// (2019-03) or a day (2019-03-12), into the first and last day it includes,
// as YYYY-MM-DD. An empty bound leaves that side open and comes back empty.
func DateRange(from, to string) (string, string, error) {
	first, _, err := dateSpan(from)
	if err != nil {
		return "", "", fmt.Errorf("--from: %w", err)
	}
	_, last, err := dateSpan(to)
	if err != nil {
		return "", "", fmt.Errorf("--to: %w", err)
	}
	if first != "" && last != "" && first > last {
		return "", "", fmt.Errorf("--from %s is after --to %s", from, to)
	}
	return first, last, nil
}

// dateSpan returns the first and last day of the year, month or day s.
func dateSpan(s string) (string, string, error) {
	if s == "" {
		return "", "", nil
	}
	m := dateBound.FindStringSubmatch(s)
	if m == nil {
		return "", "", fmt.Errorf("%q is not a date; use a year, month or day such as 2019, 2019-03 or 2019-03-12", s)
	}
	switch {
	case m[2] == "":
		return m[1] + "-01-01", m[1] + "-12-31", nil
	case m[3] == "":
		first, ok := validDate(m[1], m[2], "1")
		if !ok {
			return "", "", fmt.Errorf("%q is not a month", s)
		}
		t, _ := time.Parse(dateLayout, first)
		return first, t.AddDate(0, 1, -1).Format(dateLayout), nil
	default:
		day, ok := validDate(m[1], m[2], m[3])
		if !ok {
			return "", "", fmt.Errorf("%q is not a day", s)
		}
		return day, day, nil
	}
}
