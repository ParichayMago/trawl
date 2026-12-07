package index

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStem(t *testing.T) {
	// Each group is one word's forms, which must share a stem that no other
	// group has.
	groups := [][]string{
		{"glacier", "glaciers"},
		{"bee", "bees"},
		{"drill", "drills", "drilled", "drilling"},
		{"study", "studies", "studied", "studying"},
		{"hope", "hopes", "hoped", "hoping"},
		{"hop", "hopping"},
		{"run", "runs", "running"},
		{"box", "boxes"},
		{"wish", "wishes", "wished"},
		{"house", "houses", "housed", "housing"},
		{"city", "cities"},
		{"tie", "ties", "tied", "tying"},
		{"die", "dies", "died", "dying"},
		{"sky", "skies"},
		{"ski", "skis"},
		{"core", "cores", "cored", "coring"},
		{"rate", "rates", "rated", "rating"},
		{"cross", "crosses", "crossed"},
		{"agree", "agreed"},
		{"play", "plays", "played", "playing"},
		{"sample", "samples", "sampled", "sampling"},
		{"experiment", "experiments"},
		{"experience", "experiences"},
		{"organ", "organs"},
		{"organization", "organizations"},
		{"news"},
		{"new"},
		{"gas"},
		{"inning", "innings"},
		{"succeed", "succeeds"},
		{"radius"},
	}
	owner := make(map[string]string)
	for _, g := range groups {
		s := stem(g[0])
		for _, w := range g[1:] {
			if got := stem(w); got != s {
				t.Errorf("stem(%q) = %q, want %q, the stem of %q", w, got, s, g[0])
			}
		}
		if other, ok := owner[s]; ok {
			t.Errorf("%q and %q both have the stem %q", other, g[0], s)
		}
		owner[s] = g[0]
	}
	for _, w := range []string{"müller", "2019s", "is", "नमस्ते"} {
		if got := stem(w); got != w {
			t.Errorf("stem(%q) = %q, want it unchanged", w, got)
		}
	}
}

func TestSearchFindsOtherForms(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"glacier.md":    "The glacier retreats.",
		"glaciers.md":   "Two glaciers, then more glaciers and glaciers.",
		"bees.md":       "# Bees\nThe bees are back.",
		"drilled.md":    "We drilled ice core samples.",
		"drilling.md":   "Drilling ice cores all week.",
		"studies.md":    "Two studies of methane.",
		"study.md":      "One study of methanes.",
		"experience.md": "An experience in the field.",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(q string, opt Options) []string {
		var out []string
		for _, r := range idx.Find(q, opt, 0) {
			out = append(out, filepath.Base(r.Path))
		}
		return out
	}
	for _, c := range []struct {
		query string
		opt   Options
		want  []string // in order
	}{
		// The note with the word as typed comes first, even though the other
		// one mentions glaciers more often.
		{"glacier", Options{}, []string{"glacier.md", "glaciers.md"}},
		{"glaciers", Options{}, []string{"glaciers.md", "glacier.md"}},
		{"bee", Options{}, []string{"bees.md"}},
		{"bee", Options{Titles: true}, []string{"bees.md"}},
		{"drilled", Options{}, []string{"drilled.md", "drilling.md"}},
		{"drilling", Options{}, []string{"drilling.md", "drilled.md"}},
		{"studies", Options{}, []string{"studies.md", "study.md"}},
		{"study", Options{}, []string{"study.md", "studies.md"}},
		{`"drilled ice core"`, Options{}, []string{"drilled.md", "drilling.md"}},
		{`"drilling ice cores"`, Options{}, []string{"drilling.md", "drilled.md"}},
		{"study -methane", Options{}, nil},
		{"experiment", Options{}, nil},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}

	// A note with more of the different words still comes first, even if
	// only in other forms.
	if got := names("glacier retreat", Options{}); !reflect.DeepEqual(got, []string{"glacier.md", "glaciers.md"}) {
		t.Errorf("glacier retreat = %v", got)
	}
	if got := names("glaciers retreat", Options{}); !reflect.DeepEqual(got, []string{"glacier.md", "glaciers.md"}) {
		t.Errorf("glaciers retreat = %v, want glacier.md, with both words, first", got)
	}
	r := idx.Search("glacier", 0)
	if r[0].Exact != 1 || r[1].Exact != 0 || r[1].Matched != 1 {
		t.Errorf("glacier = %+v, want the first with the word as typed and the second without", r)
	}
}

func TestSnippetFindsOtherForms(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	body := "Notes\nThe bees were drilling.\nOne bee drilled.\nMore bees.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query string
		line  int
	}{
		{"bees", 2},
		{"bee", 3},   // as typed, over the earlier "bees"
		{"drill", 2}, // neither as typed, so the earliest
		{"bee drilled", 3},
		{`"bees drill"`, 3},
	} {
		if n, _ := Snippet(p, c.query, 0); n != c.line {
			t.Errorf("Snippet(%q) = line %d, want %d", c.query, n, c.line)
		}
	}
	long := filepath.Join(t.TempDir(), "long.md")
	if err := os.WriteFile(long, []byte("Glaciers here and there, and later one glacier.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, got := Snippet(long, "glacier", 20); got != "…later one glacier." {
		t.Errorf("short Snippet = %q, want it to show the word as typed", got)
	}
}

func TestChangedPutsWordAsTypedFirst(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"old.md": "The glacier.",
		"new.md": "The glaciers.",
	})
	now := time.Now()
	if err := os.Chtimes(filepath.Join(root, "old.md"), now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range idx.Find("glacier", Options{Since: now.Add(-24 * time.Hour)}, 0) {
		got = append(got, filepath.Base(r.Path))
	}
	if want := []string{"old.md", "new.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("--changed glacier = %v, want %v", got, want)
	}
}
