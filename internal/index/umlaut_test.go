package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestSpellings(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"müller", []string{"müller", "muller", "mueller"}},
		{"mueller", []string{"mueller", "müller"}},
		{"muller", []string{"muller", "müller"}},
		{"koehler", []string{"koehler", "köhler"}},
		{"bäume", []string{"bäume", "baume", "baeume", "bäüme", "baüme", "baeüme"}},
		{"pot", []string{"pot", "pöt"}},
		{"glen", []string{"glen"}},
	} {
		got := spellings(c.in)
		if len(got) > 0 && got[0] != c.in {
			t.Errorf("spellings(%q) starts with %q", c.in, got[0])
		}
		sort.Strings(got)
		sort.Strings(c.want)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("spellings(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// A word with many vowels still gets its ae, oe and ue tried.
	long := spellings("aouaouaouaouaoueo")
	if len(long) > maxSpellings || long[0] != "aouaouaouaouaoueo" {
		t.Errorf("spellings of a long word = %d, first %q", len(long), long[0])
	}
	found := false
	for _, s := range long {
		found = found || s == "aouaouaouaouaoüo"
	}
	if !found {
		t.Errorf("spellings of a long word miss its ue as ü: %q", long)
	}
}

func TestSearchMatchesUmlautsSpelledOut(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"umlaut.md":   "Mail from Herr Müller about Köhler and Schrödinger.",
		"pdf.md":      "Pasted: Herr Mu\u0308ller.",
		"spelled.md":  "Mail from Herr Mueller about Koehler and Schroedinger.",
		"plain.md":    "Notes on Muller.",
		"poet.md":     "A poet wrote this.",
		"pot.md":      "A pot of tea.",
		"Köhler.md":   "Nothing else.",
		"Baeume.md":   "Trees.",
		"oe-title.md": "# Gärten\nGardens.",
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
		sort.Strings(out)
		return out
	}
	for _, c := range []struct {
		query string
		opt   Options
		want  []string
	}{
		{"Mueller", Options{}, []string{"pdf.md", "spelled.md", "umlaut.md"}},
		{"Müller", Options{}, []string{"pdf.md", "plain.md", "spelled.md", "umlaut.md"}},
		{"Mu\u0308ller", Options{}, []string{"pdf.md", "plain.md", "spelled.md", "umlaut.md"}},
		{"Muller", Options{}, []string{"pdf.md", "plain.md", "umlaut.md"}},
		{"Koehler", Options{}, []string{"spelled.md", "umlaut.md"}},
		{"Köhler", Options{}, []string{"spelled.md", "umlaut.md"}},
		{"Schroedinger", Options{}, []string{"spelled.md", "umlaut.md"}},
		{"Schrödinger", Options{}, []string{"spelled.md", "umlaut.md"}},
		{"Schrodinger", Options{}, []string{"umlaut.md"}},
		{`"herr mueller"`, Options{}, []string{"pdf.md", "spelled.md", "umlaut.md"}},
		{`"herr müller"`, Options{}, []string{"pdf.md", "spelled.md", "umlaut.md"}},
		{"muel*", Options{}, []string{"pdf.md", "spelled.md", "umlaut.md"}},
		{"+mail -koehler", Options{}, nil},
		{"pot", Options{}, []string{"pot.md"}},
		{"koehler", Options{Titles: true}, []string{"Köhler.md"}},
		{"bäume", Options{Titles: true}, []string{"Baeume.md"}},
		{"gaerten", Options{Titles: true}, []string{"oe-title.md"}},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}
	// A spelling of the word counts as typed, so the umlaut and the spelled
	// out note tie and the shorter, plainer note follows on its score only.
	for _, r := range idx.Search("Mueller", 0) {
		if r.Exact != 1 {
			t.Errorf("Mueller: %s has Exact %d, want 1", r.Path, r.Exact)
		}
	}
}

func TestSnippetMatchesUmlautsSpelledOut(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	if err := os.WriteFile(p, []byte("Notes\nA mail from Herr Müller.\nMore from Mueller.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query string
		line  int
	}{
		{"mueller", 2},
		{"Müller", 2},
		{`"from mueller"`, 3},
		{`"herr mueller"`, 2},
		{"muel*", 2},
	} {
		if n, _ := Snippet(p, c.query, 0); n != c.line {
			t.Errorf("Snippet(%q) = line %d, want %d", c.query, n, c.line)
		}
	}
}
