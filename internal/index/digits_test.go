package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestTokenizeRaisedAndLoweredDigits(t *testing.T) {
	tokens, also := tokenize("CO₂ and H₂O, δ¹⁸O, ¹⁴C, retreat¹, Ca²⁺, SO₄²⁻, 10⁻³, x⁰⁴⁵⁶⁷⁸⁹₀₁₃₉")
	wantTokens := []string{"co2", "and", "h2o", "δ18o", "14c", "retreat1", "ca2", "so42", "10", "3", "x04567890139"}
	wantAlso := []string{"", "", "", "", "", "retreat", "ca", "so4", "", "", ""}
	if !reflect.DeepEqual(tokens, wantTokens) || !reflect.DeepEqual(also, wantAlso) {
		t.Errorf("tokenize = %q, %q; want %q, %q", tokens, also, wantTokens, wantAlso)
	}
}

func TestSearchRaisedAndLoweredDigits(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"sub.md":      "CO₂ and H₂O from the core.",
		"plain.md":    "CO2 and H2O from the core.",
		"isotope.md":  "# δ¹⁸O record\nThe δ¹⁸O values.",
		"isotope2.md": "d18O and δ18O again.",
		"footnote.md": "Glaciers retreat¹ quickly; see Ca²⁺.",
		"co.md":       "A co op.",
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
		{"CO2", Options{}, []string{"plain.md", "sub.md"}},
		{"CO₂", Options{}, []string{"plain.md", "sub.md"}},
		{"H2O", Options{}, []string{"plain.md", "sub.md"}},
		{"H₂O", Options{}, []string{"plain.md", "sub.md"}},
		{`"co2 and h2o"`, Options{}, []string{"plain.md", "sub.md"}},
		{"co", Options{}, []string{"co.md"}},
		{"δ18O", Options{}, []string{"isotope.md", "isotope2.md"}},
		{"δ¹⁸O", Options{}, []string{"isotope.md", "isotope2.md"}},
		{"δ18O", Options{Titles: true}, []string{"isotope.md"}},
		// A word ending in raised digits is found with and without them.
		{"retreat", Options{}, []string{"footnote.md"}},
		{"retreat1", Options{}, []string{"footnote.md"}},
		{`"retreat quickly"`, Options{}, []string{"footnote.md"}},
		{`"glaciers retreat1 quickly"`, Options{}, []string{"footnote.md"}},
		{"Ca2", Options{}, []string{"footnote.md"}},
		{"retr*", Options{}, []string{"footnote.md"}},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}

	// The footnote mark doesn't make the word count twice, nor the note longer.
	r := idx.Search("retr*", 0)
	if r2 := idx.Search("retreat", 0); len(r) != 1 || len(r2) != 1 || r[0].Score != r2[0].Score {
		t.Errorf("retr* = %+v, retreat = %+v; want the same single score", r, r2)
	}
	for _, d := range idx.Docs {
		if filepath.Base(d.Path) == "footnote.md" && d.Length != 5 {
			t.Errorf("footnote.md has length %d, want 5", d.Length)
		}
	}
}

func TestSnippetRaisedAndLoweredDigits(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	if err := os.WriteFile(p, []byte("Notes\nThe CO₂ rose.\nGlaciers retreat¹.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query, line string
		n           int
	}{
		{"co2", "The CO₂ rose.", 2},
		{"retreat", "Glaciers retreat¹.", 3},
		{"retreat1", "Glaciers retreat¹.", 3},
	} {
		if n, got := Snippet(p, c.query, 0); n != c.n || got != c.line {
			t.Errorf("Snippet(%q) = %d, %q; want %d, %q", c.query, n, got, c.n, c.line)
		}
	}
}
