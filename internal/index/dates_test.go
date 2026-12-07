package index

import (
	"os"
	"path/filepath"
	"reflect"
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
		{"year folder", "2017/interviews/schroedinger-cat-labs.md", "", "2017"},
		{"year folder at the top", "2017/x.md", "", "2017"},
		{"year folder deeper down", "archive/2017/x.md", "", "2017"},
		{"innermost year folder", "2016/2017/x.md", "", "2017"},
		{"month folder", "2017/03/x.md", "", "2017-03"},
		{"month and day folders", "2017/03/12/talks/x.md", "", "2017-03-12"},
		{"month folder not inside the year", "2017/interviews/03/x.md", "", "2017"},
		{"impossible month folder", "2017/13/x.md", "", "2017"},
		{"impossible day folder", "2017/02/30/x.md", "", "2017-02"},
		{"front matter beats year folder", "2017/x.md", "---\ndate: 2016-12-31\n---\n", "2016-12-31"},
		{"file name beats year folder", "2017/2018-01-05 plan.md", "", "2018-01-05"},
		{"not a year folder", "2017-trip/0123/12345/x.md", "", "2024-02-09"},
		{"file named like a year", "2017.md", "", "2024-02-09"},
		{"changed within the year folder's year", "2024/interviews/x.md", "", "2024-02-09"},
		{"changed within the month folder's month", "2024/02/x.md", "", "2024-02-09"},
		{"changed outside the month folder's month", "2024/03/x.md", "", "2024-03"},
		{"day folder beats the day changed", "2024/02/05/x.md", "", "2024-02-05"},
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

func TestFindDatesByYearFolder(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2017/interviews/cat.md": "schrödinger",
		"2017/03/box.md":         "schrödinger",
		"2017/2017-06-01-lab.md": "schrödinger",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		from, to string
		want     int
	}{
		{"2017", "2017", 3},
		{"2016", "", 3},
		{"", "2018", 3},
		{"2017-03", "2017-03", 1}, // only the note from the 03 folder
		{"2017-03", "2017-06", 2}, // the 03 folder and the dated file name
		{"2017-06-01", "2017", 1}, // a year-only note may be from before June
		{"2018", "", 0},
	}
	for _, c := range cases {
		first, last, err := DateRange(c.from, c.to)
		if err != nil {
			t.Fatal(err)
		}
		if got := idx.Find("schrödinger", Options{From: first, To: last}, 0); len(got) != c.want {
			t.Errorf("--from %q --to %q found %d notes, want %d", c.from, c.to, len(got), c.want)
		}
	}
}

func TestFindKeepsChangedDayInsideYearFolder(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2019/untouched.md": "permafrost",
		"2019/early.md":     "permafrost",
		"2019/edited.md":    "permafrost",
	})
	for name, when := range map[string]time.Time{
		"2019/untouched.md": time.Date(2019, 6, 15, 12, 0, 0, 0, time.Local),
		"2019/early.md":     time.Date(2019, 1, 15, 12, 0, 0, 0, time.Local),
	} {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(name)), when, when); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dates := map[string]string{}
	for _, d := range idx.Docs {
		dates[d.Path] = d.Date
	}
	want := map[string]string{"2019/untouched.md": "2019-06-15", "2019/early.md": "2019-01-15", "2019/edited.md": "2019"}
	if !reflect.DeepEqual(dates, want) {
		t.Errorf("dates = %v, want %v", dates, want)
	}
	first, last, _ := DateRange("2019-03", "2021")
	got := idx.Find("permafrost", Options{From: first, To: last}, 0)
	if len(got) != 1 || filepath.Base(got[0].Path) != "untouched.md" {
		t.Errorf("--from 2019-03 --to 2021 found %v, want only untouched.md", got)
	}
}
