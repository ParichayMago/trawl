package index

import (
	"testing"
	"time"
)

func TestNoteDate(t *testing.T) {
	mtime := time.Date(2024, 2, 9, 23, 30, 0, 0, time.Local)
	cases := []struct {
		name, rel, text, want string
	}{
		{"front matter", "2019-03-12-x.md", "---\ntitle: X\ndate: 2020-01-02\n---\n", "2020-01-02"},
		{"front matter with time", "x.md", "---\nDate: 2020-01-02T10:11:12+02:00\n---\n", "2020-01-02"},
		{"quoted, short parts", "x.md", "---\ndate: '2020-1-2'\n---\n", "2020-01-02"},
		{"slashes", "x.md", "---\ndate: 2020/01/02 10:00\n---\n", "2020-01-02"},
		{"file name", "2019/2019-03-12-interview-miriam-katz-on-methane.md", "no front matter", "2019-03-12"},
		{"file name without dashes", "20190312 interview.md", "", "2019-03-12"},
		{"file name is only a date", "2019-03-12.md", "", "2019-03-12"},
		{"unreadable front matter date", "2019-03-12-x.md", "---\ndate: March 12\n---\n", "2019-03-12"},
		{"impossible front matter date", "x.md", "---\ndate: 2019-02-30\n---\n", "2024-02-09"},
		{"date only in the text", "x.md", "---\ntitle: X\n---\ndate: 2001-01-01\n", "2024-02-09"},
		{"longer number in file name", "201903121.md", "", "2024-02-09"},
		{"date later in file name", "interview-2019-03-12.md", "", "2024-02-09"},
		{"modified", "x.md", "", "2024-02-09"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := noteDate(c.rel, c.text, mtime); got != c.want {
				t.Errorf("noteDate = %s, want %s", got, c.want)
			}
		})
	}
}

func TestDateRange(t *testing.T) {
	cases := []struct{ from, to, first, last string }{
		{"2019-03", "2021", "2019-03-01", "2021-12-31"},
		{"2019", "2019-02", "2019-01-01", "2019-02-28"},
		{"2020-2-29", "2024-02", "2020-02-29", "2024-02-29"},
		{"", "2021-12-31", "", "2021-12-31"},
		{"2021-12-31", "", "2021-12-31", ""},
		{"2021-05", "2021-05", "2021-05-01", "2021-05-31"},
	}
	for _, c := range cases {
		first, last, err := DateRange(c.from, c.to)
		if err != nil || first != c.first || last != c.last {
			t.Errorf("DateRange(%q, %q) = %q, %q, %v; want %q, %q", c.from, c.to, first, last, err, c.first, c.last)
		}
	}
	for _, bad := range [][2]string{{"2019-13", ""}, {"", "2019-02-29"}, {"19", ""}, {"2019-03-12x", ""}, {"2022", "2021"}} {
		if _, _, err := DateRange(bad[0], bad[1]); err == nil {
			t.Errorf("DateRange(%q, %q) accepted", bad[0], bad[1])
		}
	}
}
