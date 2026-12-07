package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestQueryPrefixes(t *testing.T) {
	got := parseQuery(`Glaci* "ice cor*" -perma* +roads* gla*er * **`)
	want := []term{
		{words: []string{"glaci*"}},
		{words: []string{"ice", "cor*"}, required: true},
		{words: []string{"perma*"}, excluded: true},
		{words: []string{"roads*"}, required: true},
		{words: []string{"gla*"}},
		{words: []string{"er"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseQuery = %+v, want %+v", got, want)
	}
}

func TestSearchPrefix(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2019/glacier.md":          "---\ntags: [field]\ndate: 2019-04-01\n---\nThe glacier retreats.",
		"2019/glaciers.md":         "---\ntags: [field]\ndate: 2019-08-01\n---\nTwo glaciers and permafrost.",
		"2020/glaciology.md":       "---\ntags: [reading]\ndate: 2020-01-01\n---\n# Glaciology primer\nIce core basics.",
		"2020/drafts/englacial.md": "Englacial channels, no match.",
		"2021/glaze.md":            "A glaze of ice coring today.",
		"2021/Glacial lakes.md":    "Lakes.",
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
		{"glaci*", Options{}, []string{"glacier.md", "glaciers.md", "glaciology.md"}},
		{"GLACI*", Options{}, []string{"glacier.md", "glaciers.md", "glaciology.md"}},
		{"glacier", Options{}, []string{"glacier.md", "glaciers.md"}},
		{"glaci* -perma*", Options{}, []string{"glacier.md", "glaciology.md"}},
		{"+glaci* +perma*", Options{}, []string{"glaciers.md"}},
		{`"ice cor*"`, Options{}, []string{"glaciology.md", "glaze.md"}},
		{`"ice core*"`, Options{}, []string{"glaciology.md"}},
		{"glaci*", Options{Titles: true}, []string{"Glacial lakes.md", "glacier.md", "glaciers.md", "glaciology.md"}},
		{"primer glaci*", Options{Titles: true, Folders: anywhere("2020")}, []string{"glaciology.md"}},
		{"glaci*", Options{Tags: []string{"field"}}, []string{"glacier.md", "glaciers.md"}},
		{"glaci*", Options{From: "2019-06-01", To: "2020-12-31"}, []string{"glaciers.md", "glaciology.md"}},
		{"glaci*", Options{Folders: anywhere("2020")}, []string{"glaciology.md"}},
		{"-glaci*", Options{Folders: anywhere("2020")}, []string{"englacial.md"}},
		{"zzz*", Options{}, nil},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}

	// A prefix is one term: matching it through several words counts once
	// toward Matched, and its score adds up every matching word.
	r := idx.Search("glaci* glacier", 0)
	if len(r) != 3 || filepath.Base(r[0].Path) != "glacier.md" || r[0].Matched != 2 || r[0].Exact != 2 ||
		filepath.Base(r[1].Path) != "glaciers.md" || r[1].Matched != 2 || r[1].Exact != 1 || r[2].Matched != 1 {
		t.Errorf("glaci* glacier = %+v, want glacier.md with 2 terms as typed, glaciers.md with 2 terms, one as typed, then glaciology.md with 1", r)
	}
}

func TestSnippetPrefix(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	body := "Nothing here.\nTwo glaciers, one glacial lake.\nIce\ncoring notes.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Snippet(p, "glaci*", 0); n != 2 || got != "Two glaciers, one glacial lake." {
		t.Errorf("Snippet = %d, %q; want line 2", n, got)
	}
	if _, got := Snippet(p, "glaci*", 20); got != "Two glaciers, one…" {
		t.Errorf("short Snippet = %q", got)
	}
	if n, _ := Snippet(p, `"ice cor*"`, 0); n != 3 {
		t.Errorf("Snippet for a phrase with a prefix = line %d, want 3", n)
	}
}
