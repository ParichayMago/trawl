package index

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestInFolder(t *testing.T) {
	cases := []struct {
		rel, pattern string
		want         bool
	}{
		{"2019/a.md", "2019", true},
		{"2019/interviews/a.md", "2019", true},
		{"2019/interviews/a.md", "2019/interviews", true},
		{"2019/interviews/deep/a.md", "2019/interviews", true},
		{"2019/drafts/a.md", "2019/interviews", false},
		{"2019a/a.md", "2019", false},
		{"a.md", "2019", false},
		{"a.md", "", true},
		{"archive/2019/a.md", "2019", false},
		{"2019/drafts/a.md", "*/drafts", true},
		{"2019/drafts/old/a.md", "*/drafts", true},
		{"drafts/a.md", "*/drafts", false},
		{"drafts/a.md", "**/drafts", true},
		{"x/2019/drafts/a.md", "**/drafts", true},
		{"x/2019/a.md", "**/drafts", false},
		{"2019/Interviews/a.md", "2019/interviews", true},
		{"2019/interviews/a.md", "201?/inter*", true},
		{"2018/a.md", "201[89]", true},
		{"x/2019/interviews/a.md", "**/2019/**/interviews", true},
	}
	for _, c := range cases {
		if got := inFolder(c.rel, c.pattern); got != c.want {
			t.Errorf("inFolder(%q, %q) = %v, want %v", c.rel, c.pattern, got, c.want)
		}
	}
}

// anywhere makes Folders that count from every indexed folder.
func anywhere(patterns ...string) []Folder {
	var out []Folder
	for _, p := range patterns {
		out = append(out, Folder{Root: -1, Pattern: p})
	}
	return out
}

func TestFolderPattern(t *testing.T) {
	idx := &Index{Roots: []string{"/home/me/notes", "/home/me/transcripts"}}
	cases := []struct {
		folder, cwd string
		want        Folder
	}{
		{"2019", "/tmp", Folder{-1, "2019"}},
		{"2019/interviews/", "/tmp", Folder{-1, "2019/interviews"}},
		{"/home/me/notes/2019/interviews", "/tmp", Folder{0, "2019/interviews"}},
		{".", "/home/me/notes/2019", Folder{0, "2019"}},
		{"./interviews", "/home/me/notes/2019", Folder{0, "2019/interviews"}},
		{"../2020", "/home/me/notes/2019", Folder{0, "2020"}},
		{"/home/me/notes", "/tmp", Folder{0, ""}},
		{"**/drafts", "/tmp", Folder{-1, "**/drafts"}},
		{"/home/me/transcripts", "/tmp", Folder{1, ""}},
		{"./2019", "/home/me/transcripts", Folder{1, "2019"}},
		{"../notes/2019", "/home/me/transcripts", Folder{0, "2019"}},
		{"transcripts", "/home/me", Folder{-1, "transcripts"}},
	}
	for _, c := range cases {
		got, err := idx.FolderPattern(c.folder, c.cwd)
		if err != nil || got != c.want {
			t.Errorf("FolderPattern(%q, %q) = %v, %v; want %v", c.folder, c.cwd, got, err, c.want)
		}
	}
	for _, bad := range [][2]string{{"/home/me/other", "/tmp"}, {"..", "/home/me/notes"}, {"./x", "/tmp"}, {"2019/[", "/tmp"}, {"/home/me/transcripts-old", "/tmp"}} {
		if got, err := idx.FolderPattern(bad[0], bad[1]); err == nil {
			t.Errorf("FolderPattern(%q, %q) = %v, want an error", bad[0], bad[1], got)
		}
	}
}

func TestFindInFolders(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2019/a.md":            "permafrost",
		"2019/interviews/b.md": "permafrost",
		"2019/drafts/c.md":     "permafrost",
		"2020/drafts/d.md":     "permafrost",
		"2020/e.md":            "permafrost",
		"drafts/f.md":          "permafrost",
		"g.md":                 "permafrost",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(q string, folders ...string) []string {
		var out []string
		for _, r := range idx.Find(q, Options{Folders: anywhere(folders...)}, 0) {
			rel, _ := filepath.Rel(root, r.Path)
			out = append(out, filepath.ToSlash(rel))
		}
		sort.Strings(out)
		return out
	}
	for _, c := range []struct {
		query   string
		folders []string
		want    []string
	}{
		{"permafrost", []string{"2019"}, []string{"2019/a.md", "2019/drafts/c.md", "2019/interviews/b.md"}},
		{"permafrost", []string{"2019/interviews"}, []string{"2019/interviews/b.md"}},
		{"permafrost", []string{"*/drafts"}, []string{"2019/drafts/c.md", "2020/drafts/d.md"}},
		{"permafrost", []string{"**/drafts"}, []string{"2019/drafts/c.md", "2020/drafts/d.md", "drafts/f.md"}},
		{"permafrost", []string{"2019/interviews", "2020"}, []string{"2019/interviews/b.md", "2020/drafts/d.md", "2020/e.md"}},
		{"", []string{"2020"}, []string{"2020/drafts/d.md", "2020/e.md"}},
	} {
		if got := names(c.query, c.folders...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Find(%q, folders %q) = %v, want %v", c.query, c.folders, got, c.want)
		}
	}
	if !idx.HasFolder(Folder{-1, "**/drafts"}) || idx.HasFolder(Folder{-1, "2021"}) || idx.HasFolder(Folder{-1, "interviews"}) {
		t.Error("HasFolder gives wrong answers")
	}
}
