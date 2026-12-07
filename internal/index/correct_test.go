package index

import (
	"reflect"
	"testing"
)

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"permafrost", "permafrost", 0},
		{"permafrsot", "permafrost", 1}, // two letters swapped
		{"schrodingr", "schrodinger", 1},
		{"besancn", "besancon", 1},
		{"metahne", "methane", 1},
		{"glacer", "glacier", 1},
		{"glcer", "glacier", 2},
		{"abc", "xyz", 3},
		{"", "ab", 2},
	} {
		if got := editDistance([]rune(c.a), []rune(c.b), 5); got != c.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := editDistance([]rune(c.a), []rune(c.b), 0); c.want > 0 && got < 1 {
			t.Errorf("editDistance(%q, %q) with limit 0 = %d, want more than 0", c.a, c.b, got)
		}
	}
}

func TestCorrect(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"permafrost.md": "# Permafrost roads\nPermafrost thaw under the roads; methane.",
		"names.md":      "Schrödinger visited Besançon. Permafrost again.",
		"cat.md":        "The cat sat. Cars and a cart.",
		"cart.md":       "A cart.",
		"title.md":      "---\ntitle: Ice core log\n---\nDrilling notes about the glacier.",
		"2019.md":       "Notes from 2019.",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query  string
		titles bool
		want   string
		fixes  []Correction
	}{
		{"permafrsot", false, "permafrost", []Correction{{"permafrsot", "permafrost"}}},
		{"Schrodingr", false, "schrödinger", []Correction{{"schrodingr", "schrödinger"}}},
		{"Schroedingr", false, "schrödinger", []Correction{{"schroedingr", "schrödinger"}}},
		{"Besancn", false, "besancon", []Correction{{"besancn", "besancon"}}},
		{"Besançn", false, "besancon", []Correction{{"besancn", "besancon"}}},
		{"+permafrsot roads -metahne", false, "+permafrost roads -methane", []Correction{{"permafrsot", "permafrost"}, {"metahne", "methane"}}},
		{`"permafrst thaw" permafrst`, false, `"permafrost thaw" permafrost`, []Correction{{"permafrst", "permafrost"}}},
		{`-"permafrst thaw"`, false, `-"permafrost thaw"`, []Correction{{"permafrst", "permafrost"}}},
		// Of cars and cart, one change from cara, cart is in more notes.
		{"cara", false, "cart", []Correction{{"cara", "cart"}}},
		// Words found in some form, or too short, too far off, with digits
		// or ending in "*", are left alone.
		{"Permafrost roads", false, "Permafrost roads", nil},
		{"permafrsot glaciers", false, "permafrost glaciers", []Correction{{"permafrsot", "permafrost"}}},
		{"qxj", false, "qxj", nil},
		{"zx", false, "zx", nil},
		{"zzzzzzzz", false, "zzzzzzzz", nil},
		{"2018", false, "2018", nil},
		{"permafrsot*", false, "permafrsot*", nil},
		// With titles, a word in the notes' text stays, and others are
		// corrected to words in titles.
		{"glacier", true, "glacier", nil},
		{"rods", true, "roads", []Correction{{"rods", "roads"}}},
	} {
		got, fixes := idx.Correct(c.query, c.titles)
		if got != c.want || !reflect.DeepEqual(fixes, c.fixes) {
			t.Errorf("Correct(%q, %v) = %q, %v; want %q, %v", c.query, c.titles, got, fixes, c.want, c.fixes)
		}
	}
}
