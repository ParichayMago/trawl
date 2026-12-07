package index

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestNoteTags(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"flow list", "---\ntitle: X\ntags: [glaciology, Interview]\n---\n", []string{"glaciology", "interview"}},
		{"block list", "---\ntags:\n  - glaciology\n  - interview\ndate: 2021-01-01\n---\n", []string{"glaciology", "interview"}},
		{"block list at key indent", "---\ntags:\n- glaciology\n\n- interview\n---\n", []string{"glaciology", "interview"}},
		{"quoted and hashed", "---\ntags: [\"#field work\", 'interview', interview]\n---\n", []string{"field work", "interview"}},
		{"flow list over lines", "---\ntags: [glaciology,\n  interview]\n---\n", []string{"glaciology", "interview"}},
		{"comma separated", "---\ntags: glaciology, interview\n---\n", []string{"glaciology", "interview"}},
		{"single tag key", "---\nTag: interview\n---\n", []string{"interview"}},
		{"nested", "---\ntags: [project/ice-core]\n---\n", []string{"project/ice-core"}},
		{"CRLF", "---\r\ntags:\r\n  - interview\r\n---\r\n", []string{"interview"}},
		{"empty", "---\ntags: []\n---\n", nil},
		{"no front matter", "tags: [interview]\n", nil},
		{"unclosed front matter", "---\ntags: [interview]\n", nil},
		{"tags only in the text", "---\ntitle: X\n---\ntags: [interview]\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := noteTags(c.text); !reflect.DeepEqual(got, c.want) {
				t.Errorf("noteTags = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFindWithTags(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"a.md": "---\ntags: [interview, glaciology]\n---\nPermafrost and roads.",
		"b.md": "---\ntags:\n  - interview\n---\nNothing frozen here.",
		"c.md": "---\ntags: [glaciology]\n---\nPermafrost permafrost.",
		"d.md": "Permafrost, no front matter.",
		"e.md": "---\ntags: [interview, methane]\n---\n# Methane permafrost talk\nPermafrost and methane.",
		"f.md": "---\ntags: [project/ice-core]\n---\nCores.",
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
		{"permafrost", Options{Tags: []string{"interview"}}, []string{"a.md", "e.md"}},
		{"permafrost", Options{Tags: []string{"#Interview", "glaciology"}}, []string{"a.md"}},
		{"permafrost -methane", Options{Tags: []string{"interview"}}, []string{"a.md"}},
		{"", Options{Tags: []string{"interview"}}, []string{"a.md", "b.md", "e.md"}},
		{"-methane", Options{Tags: []string{"interview"}}, []string{"a.md", "b.md"}},
		{"", Options{Tags: []string{"project"}}, []string{"f.md"}},
		{"", Options{Tags: []string{"proj"}}, nil},
		{"methane", Options{Titles: true, Tags: []string{"interview"}}, []string{"e.md"}},
		{"", Options{}, nil},
		{"-methane", Options{}, nil},
	} {
		if got := names(c.query, c.opt); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", c.query, c.opt, got, c.want)
		}
	}
	if !idx.HasTag("Glaciology") || !idx.HasTag("project") || idx.HasTag("interviews") {
		t.Error("HasTag gives wrong answers")
	}
}
