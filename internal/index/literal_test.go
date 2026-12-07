package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestLiteralSearch(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"spelled.md":  "Mail from Mueller.",
		"upper.md":    "MAIL FROM MUELLER.",
		"umlaut.md":   "Mail from Herr Müller.",
		"pdf.md":      "Pasted: Herr Mu\u0308ller.",
		"plain.md":    "Muller again.",
		"glacier.md":  "The glacier.",
		"glaciers.md": "The glaciers.",
		"street.md":   "Die Straße.",
		"sub.md":      "CO₂ rose.",
		"co2.md":      "CO2 rose.",
		"footnote.md": "Glaciers retreat¹.",
		"Köhler.md":   "Nothing.",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(q string, opt Options) []string {
		opt.Literal = true
		var out []string
		for _, r := range idx.Find(q, opt, 0) {
			out = append(out, filepath.Base(r.Path))
			if r.Exact != r.Matched {
				t.Errorf("%q: %s has Exact %d but Matched %d", q, r.Path, r.Exact, r.Matched)
			}
		}
		sort.Strings(out)
		return out
	}
	for _, c := range []struct {
		query string
		opt   Options
		want  []string
	}{
		{"Mueller", Options{}, []string{"spelled.md", "upper.md"}},
		{"Müller", Options{}, []string{"pdf.md", "umlaut.md"}},
		{"Mu\u0308ller", Options{}, []string{"pdf.md", "umlaut.md"}},
		{"Muller", Options{}, []string{"plain.md"}},
		{"Mulller", Options{}, nil}, // no correction
		{"glacier", Options{}, []string{"glacier.md"}},
		{"glaciers", Options{}, []string{"footnote.md", "glaciers.md"}},
		{"strasse", Options{}, nil},
		{"Straße", Options{}, []string{"street.md"}},
		{"CO2", Options{}, []string{"co2.md"}},
		{"CO₂", Options{}, []string{"sub.md"}},
		{"retreat", Options{}, []string{"footnote.md"}},
		{"retreat¹", Options{}, []string{"footnote.md"}},
		{"retreat1", Options{}, nil},
		{"muel*", Options{}, []string{"spelled.md", "upper.md"}},
		{"mü*", Options{}, []string{"pdf.md", "umlaut.md"}},
		{`"herr müller"`, Options{}, []string{"pdf.md", "umlaut.md"}},
		{"+mail -müller", Options{}, []string{"spelled.md", "upper.md"}},
		{"mail -mueller", Options{}, []string{"umlaut.md"}},
		{"Koehler", Options{Titles: true}, nil},
		{"köhler", Options{Titles: true}, []string{"Köhler.md"}},
		{"-mueller", Options{Folders: anywhere("")}, []string{"Köhler.md", "co2.md", "footnote.md", "glacier.md", "glaciers.md", "pdf.md", "plain.md", "street.md", "sub.md", "umlaut.md"}},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("literal Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}
}

func TestLiteralSnippet(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "n.md")
	if err := os.WriteFile(p, []byte("Notes\nHerr Müller wrote.\nThen Mueller wrote.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query   string
		literal bool
		line    int
	}{
		{"Mueller", false, 2},
		{"Mueller", true, 3},
		{"müller", true, 2},
		{"muller", true, 0},
		{`"then mueller"`, true, 3},
	} {
		if n, _ := idx.Snippet(p, c.query, 0, c.literal); n != c.line {
			t.Errorf("Snippet(%q, literal %v) = line %d, want %d", c.query, c.literal, n, c.line)
		}
	}
}
