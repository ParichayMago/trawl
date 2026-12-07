package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChangedSince(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 30, 0, 0, time.Local)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	for s, want := range map[string]time.Time{
		"today":      day(2026, 12, 7),
		"1d":         day(2026, 12, 7),
		"2d":         day(2026, 12, 6),
		"7d":         day(2026, 12, 1),
		"1w":         day(2026, 12, 1),
		"2w":         day(2026, 11, 24),
		"10d":        day(2026, 11, 28),
		"2026-12-01": day(2026, 12, 1),
		"2026-11":    day(2026, 11, 1),
		"2026":       day(2026, 1, 1),
	} {
		got, err := ChangedSince(s, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("ChangedSince(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
	for _, bad := range []string{"", "0d", "week", "3", "3h", "-2d", "2026-13", "yesterday"} {
		if _, err := ChangedSince(bad, now); err == nil {
			t.Errorf("ChangedSince(%q) accepted", bad)
		}
	}
}

func TestFindSinceListsNewestFirst(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2019/old.md":     "permafrost roads",
		"2019/week.md":    "permafrost",
		"2019/today.md":   "permafrost",
		"2019/both.md":    "permafrost roads",
		"2019/nothing.md": "glacier",
	})
	now := time.Now()
	for name, when := range map[string]time.Time{
		"2019/old.md":     now.AddDate(0, 0, -30),
		"2019/week.md":    now.AddDate(0, 0, -3),
		"2019/today.md":   now.Add(-time.Minute),
		"2019/both.md":    now.AddDate(0, 0, -5),
		"2019/nothing.md": now.Add(-2 * time.Minute),
	} {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(name)), when, when); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	since, err := ChangedSince("7d", now)
	if err != nil {
		t.Fatal(err)
	}
	names := func(rs []Result) []string {
		var out []string
		for _, r := range rs {
			out = append(out, filepath.Base(r.Path))
		}
		return out
	}
	check := func(query string, opt Options, want ...string) {
		t.Helper()
		got := names(idx.Find(query, opt, 0))
		if len(got) != len(want) {
			t.Errorf("Find(%q) = %v, want %v", query, got, want)
			return
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("Find(%q) = %v, want %v", query, got, want)
				return
			}
		}
	}
	check("", Options{Since: since}, "today.md", "nothing.md", "week.md", "both.md")
	check("permafrost", Options{Since: since}, "today.md", "week.md", "both.md")
	// A note with more of the words still comes first.
	check("permafrost roads", Options{Since: since}, "both.md", "today.md", "week.md")
	check("permafrost", Options{Since: since, From: "2019-01-01", To: "2019-12-31"}, "today.md", "week.md", "both.md")
	check("-roads", Options{Since: since}, "today.md", "nothing.md", "week.md")
	if r := idx.Find("", Options{Since: since}, 1); len(r) != 1 || !r[0].Modified.Equal(now.Add(-time.Minute)) {
		t.Errorf("newest result = %v, want today.md changed a minute ago", r)
	}
}
