package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestFold(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Schrödinger", "schrödinger"},
		{"Schro\u0308dinger", "schrödinger"}, // o + combining diaeresis, as pasted from a PDF
		{"Müller", "müller"},
		{"MÜLLER", "müller"},
		{"Noël", "noel"}, // only a, o and u keep their dots
		{"u\u0308\u0301", "ü"},
		{"Besançon", "besancon"},
		{"Lefèvre", "lefevre"},
		{"Straße", "strasse"},
		{"STRAẞE", "strasse"},
		{"Łódź", "lodz"},
		{"Søren", "soren"},
		{"Æsir", "aesir"},
		{"cœur", "coeur"},
		{"İstanbul", "istanbul"},
		{"ﬁeld", "field"},      // ligature
		{"Ｇｌａｃｉｅｒ", "glacier"}, // full-width
		{"Ạại", "aai"},
		{"АЁ", "ае"},
		{"한국어", "한국어"},
		{"नमस्ते", "नमस्ते"}, // Devanagari vowel signs stay
		{"plain", "plain"},
	} {
		if got := fold(c.in); got != c.want {
			t.Errorf("fold(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTokenizeKeepsCombiningMarksInWords(t *testing.T) {
	got := Tokenize("Erwin Schro\u0308dinger's cat, \u0301alone, नमस्ते दुनिया")
	want := []string{"erwin", "schrödinger", "s", "cat", "alone", "नमस्ते", "दुनिया"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokenize = %q, want %q", got, want)
	}
}

func TestSearchIgnoresAccents(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"composed.md":  "Schrödinger's equation, with Müller.",
		"plain.md":     "Schrodinger again, then Muller in Besancon.",
		"pdf.md":       "# Schro\u0308dinger\nQuoted from a PDF: Lefe\u0300vre on the ﬁeld.",
		"street.md":    "---\ntitle: Straße\n---\nWe met in Besançon on the Hauptstraße.",
		"strasse.md":   "The hauptstrasse, spelled out; Lefevre too.",
		"unrelated.md": "Nothing to see.",
		"korean/한국.md": "한국어 메모",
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
	schrodinger := []string{"composed.md", "pdf.md", "plain.md"}
	for _, c := range []struct {
		query string
		opt   Options
		want  []string
	}{
		{"Schrodinger", Options{}, schrodinger},
		{"Schrödinger", Options{}, schrodinger},
		{"Schro\u0308dinger", Options{}, schrodinger},
		{"schröd*", Options{}, schrodinger},
		{"Muller", Options{}, []string{"composed.md", "plain.md"}},
		{"Müller", Options{}, []string{"composed.md", "plain.md"}},
		{"Besancon", Options{}, []string{"plain.md", "street.md"}},
		{"Besançon", Options{}, []string{"plain.md", "street.md"}},
		{"Lefevre", Options{}, []string{"pdf.md", "strasse.md"}},
		{"Lefèvre", Options{}, []string{"pdf.md", "strasse.md"}},
		{"hauptstrasse", Options{}, []string{"strasse.md", "street.md"}},
		{"Hauptstraße", Options{}, []string{"strasse.md", "street.md"}},
		{`"in besancon"`, Options{}, []string{"plain.md", "street.md"}},
		{"+muller -besançon", Options{}, []string{"composed.md"}},
		{"field", Options{}, []string{"pdf.md"}},
		{"strasse", Options{Titles: true}, []string{"strasse.md", "street.md"}}, // strasse.md by its file name
		{"schrodinger", Options{Titles: true}, []string{"pdf.md"}},
		{"한국어", Options{}, []string{"한국.md"}},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}
}

func TestSnippetIgnoresAccents(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pdf.md")
	body := "Notes\nFrom the paper by Erwin Schro\u0308dinger and Müller.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"schrodinger", "Schrödinger", `"erwin schrodinger"`, "muller"} {
		if n, got := Snippet(p, q, 0); n != 2 || got != "From the paper by Erwin Schro\u0308dinger and Müller." {
			t.Errorf("Snippet(%q) = %d, %q; want line 2 as written", q, n, got)
		}
	}
}
