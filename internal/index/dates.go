package index

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const dateLayout = "2006-01-02"

var (
	frontMatterDate = regexp.MustCompile(`^(?i:date)\s*:\s*["']?(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(?:$|[^\d])`)
	fileNameDate    = regexp.MustCompile(`^(\d{4})-?(\d{2})-?(\d{2})(?:$|[^\d])`)
	dateBound       = regexp.MustCompile(`^(\d{4})(?:-(\d{1,2})(?:-(\d{1,2}))?)?$`)
	yearFolder      = regexp.MustCompile(`^[1-9]\d{3}$`)
	monthDayFolder  = regexp.MustCompile(`^\d{2}$`)
)

// noteDate returns the date of a note: the date field of its front matter,
// or else a date at the start of its file name, such as
// 2019-03-12-interview.md or 20190312 interview.md, or else the year folder
// it sits in, as folderDate finds it, or else the day it was last modified.
// The day it was last modified also stands when it falls within what the
// year folder gives. The date is YYYY-MM-DD, except that a note last
// modified outside its year folder's year is dated YYYY, or YYYY-MM if a
// month folder narrows it down.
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
	day := modified.Local().Format(dateLayout)
	if d := folderDate(rel); d != "" {
		if first, last := dateBounds(d); day < first || day > last {
			return d
		}
	}
	return day
}

// folderDate returns the date the folders holding the note at rel give it:
// the year of the innermost folder named like 2017, refined by a month
// folder such as 03 directly inside it and a day folder such as 12 directly
// inside that, as YYYY, YYYY-MM or YYYY-MM-DD. It returns "" if no folder
// holding the note is named like a year.
func folderDate(rel string) string {
	dirs := strings.Split(path.Dir(rel), "/")
	for i := len(dirs) - 1; i >= 0; i-- {
		if !yearFolder.MatchString(dirs[i]) {
			continue
		}
		date := dirs[i]
		if i+1 < len(dirs) && monthDayFolder.MatchString(dirs[i+1]) {
			if _, ok := validDate(dirs[i], dirs[i+1], "1"); ok {
				date += "-" + dirs[i+1]
				if i+2 < len(dirs) && monthDayFolder.MatchString(dirs[i+2]) {
					if d, ok := validDate(dirs[i], dirs[i+1], dirs[i+2]); ok {
						date = d
					}
				}
			}
		}
		return date
	}
	return ""
}

// dateBounds returns the first and last day, as YYYY-MM-DD, of a note date
// as noteDate makes it.
func dateBounds(date string) (string, string) {
	if len(date) == len(dateLayout) {
		return date, date
	}
	first, last, err := dateSpan(date)
	if err != nil {
		return date, date
	}
	return first, last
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
