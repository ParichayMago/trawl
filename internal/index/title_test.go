package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestNoteTitle(t *testing.T) {
	cases := []struct {
		name, text, title string
		line              int
	}{
		{"front matter", "---\ndate: 2021-03-04\ntags: [ice]\nTitle: Ice core drilling\n---\n# Other heading\n", "Ice core drilling", 4},
		{"quoted", "---\ntitle: \"Ice core: day 2\"\n---\n", "Ice core: day 2", 2},
		{"single quoted", "---\ntitle: 'Ice core'\n...\n", "Ice core", 2},
		{"CRLF", "---\r\ntitle: Ice core\r\n---\r\n", "Ice core", 2},
		{"front matter without title", "---\ntags: [ice]\n---\nintro\n## Ice core\n", "Ice core", 5},
		{"block scalar title", "---\ntitle: >\n  Ice core\n---\n# Heading\n", "Heading", 5},
		{"nested title is not the note's", "---\nsource:\n  title: Xenon\n---\n# Heading\n", "Heading", 5},
		{"heading", "intro line\n\n#  Ice core  ##\nmore", "Ice core", 3},
		{"heading level 3", "### Ice core", "Ice core", 1},
		{"hashtag is not a heading", "#icecore #todo\n# Real title\n", "Real title", 2},
		{"empty heading skipped", "#\n# Real title\n", "Real title", 2},
		{"code block", "```bash\n# not a title\n```\n~~~\n# nor this\n~~~\n# Title\n", "Title", 7},
		{"indented four is not a heading", "    # code\n# Title\n", "Title", 2},
		{"unclosed front matter", "---\ntitle: Nope\n# Title\n", "Title", 3},
		{"no title", "just text\nand more", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			title, line := noteTitle(c.text)
			if title != c.title || line != c.line {
				t.Errorf("noteTitle = %q, line %d; want %q, line %d", title, line, c.title, c.line)
			}
		})
	}
	if got := titleText("2021/Ice core drilling.md", "no title here"); got != "Ice core drilling" {
		t.Errorf("titleText without a title = %q, want the file name", got)
	}
}

func TestSearchTitles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"xenon.md":         "# Xenon pitch\nXenon in ice core bubbles; see the ice core notes. Ice core, ice core, ice core.",
		"drilling.md":      "---\ntitle: Ice core drilling\ntags: [field]\n---\nWe went to Greenland.",
		"heading.md":       "Some intro.\n# Notes on the ice core record\nText.",
		"Ice core list.md": "1. first\n2. second",
		"apart.md":         "# Ice and core samples\nIce core everywhere in the text.",
		"methane.md":       "# Ice core methane\nText.",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(q string) []string {
		var out []string
		for _, r := range idx.SearchTitles(q, 0) {
			out = append(out, filepath.Base(r.Path))
		}
		sort.Strings(out)
		return out
	}
	for q, want := range map[string][]string{
		"ice core":            {"Ice core list.md", "apart.md", "drilling.md", "heading.md", "methane.md"},
		`"ice core"`:          {"Ice core list.md", "drilling.md", "heading.md", "methane.md"},
		`"ice core" -methane`: {"Ice core list.md", "drilling.md", "heading.md"},
		"xenon":               {"xenon.md"},
		"greenland":           nil,
		"field":               nil,
	} {
		if got := names(q); !reflect.DeepEqual(got, want) {
			t.Errorf("SearchTitles(%s) = %v, want %v", q, got, want)
		}
	}
	if got := idx.Search(`"ice core"`, 0); filepath.Base(got[0].Path) != "xenon.md" {
		t.Errorf("full-text search should still put xenon.md first, got %s", got[0].Path)
	}
}

func TestTitle(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "n.md")
	if err := os.WriteFile(p, []byte("---\ntags: [x]\ntitle:  Ice core  \n---\n# H\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Title(p); n != 3 || got != "title:  Ice core" {
		t.Errorf("Title = %d, %q; want 3, the title line", n, got)
	}
	q := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(q, []byte("no title"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Title(q); n != 0 || got != "" {
		t.Errorf("Title without a title line = %d, %q", n, got)
	}
}
