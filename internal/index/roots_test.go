package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// twoFolders makes a notes folder and a transcripts folder beside it, both
// holding a 2019/a.md, and returns their paths.
func twoFolders(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	notes, transcripts := filepath.Join(base, "notes"), filepath.Join(base, "transcripts")
	writeFiles(t, notes, map[string]string{
		"2019/a.md":    "---\ntags: [field]\n---\npermafrost roads",
		"2020/plan.md": "permafrost plan",
		"drafts/x.md":  "glacier",
	})
	writeFiles(t, transcripts, map[string]string{
		"2019/a.md":            "---\ntags: [interview]\n---\nInterview about permafrost",
		"2019/katz.md":         "methane and permafrost",
		"2021/interviews/b.md": "glacier interview",
	})
	age(t, notes)
	age(t, transcripts)
	return notes, transcripts
}

// found lists the notes in rs by their absolute paths, sorted.
func found(rs []Result) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Path)
	}
	sort.Strings(out)
	return out
}

func TestBuildSeveralFolders(t *testing.T) {
	notes, transcripts := twoFolders(t)
	idx, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := func(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	check := func(query string, opt Options, want ...string) {
		t.Helper()
		sort.Strings(want)
		if got := found(idx.Find(query, opt, 0)); !reflect.DeepEqual(got, want) {
			t.Errorf("Find(%q, %+v) = %v, want %v", query, opt, got, want)
		}
	}
	check("permafrost", Options{}, in(notes, "2019/a.md"), in(notes, "2020/plan.md"), in(transcripts, "2019/a.md"), in(transcripts, "2019/katz.md"))
	check(`"about permafrost"`, Options{}, in(transcripts, "2019/a.md"))
	check("permafrost", Options{Tags: []string{"interview"}}, in(transcripts, "2019/a.md"))
	check("permafrost", Options{From: "2019-01-01", To: "2019-12-31"}, in(notes, "2019/a.md"), in(transcripts, "2019/a.md"), in(transcripts, "2019/katz.md"))
	check("glacier", Options{Folders: anywhere("**/interviews")}, in(transcripts, "2021/interviews/b.md"))
	check("permafrost", Options{Folders: anywhere("2019")}, in(notes, "2019/a.md"), in(transcripts, "2019/a.md"), in(transcripts, "2019/katz.md"))
	check("permafrost", Options{Folders: []Folder{{Root: 1, Pattern: "2019"}}}, in(transcripts, "2019/a.md"), in(transcripts, "2019/katz.md"))
	check("", Options{Folders: []Folder{{Root: 0, Pattern: ""}}}, in(notes, "2019/a.md"), in(notes, "2020/plan.md"), in(notes, "drafts/x.md"))

	path := filepath.Join(t.TempDir(), "index.gob")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := found(loaded.Search("permafrost", 0)), found(idx.Search("permafrost", 0)); !reflect.DeepEqual(got, want) {
		t.Errorf("loaded index finds %v, want %v", got, want)
	}
}

func TestBuildRejectsOverlappingFolders(t *testing.T) {
	notes, transcripts := twoFolders(t)
	for _, roots := range [][]string{
		{notes, notes},
		{notes, filepath.Join(notes, "2019")},
		{filepath.Join(notes, "2019"), notes},
		{notes, transcripts, notes + "/./"},
	} {
		if _, err := Build(roots, nil); err == nil {
			t.Errorf("Build(%q) accepted overlapping folders", roots)
		}
	}
	if _, err := Build([]string{notes, notes + "-other"}, nil); err == nil || !strings.Contains(err.Error(), "-other") {
		t.Errorf("Build with a missing folder = %v", err)
	}
}

func TestUpdateSeveralFolders(t *testing.T) {
	notes, transcripts := twoFolders(t)
	idx, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, notes, map[string]string{"2019/a.md": "permafrost roads, then sastrugi"})
	writeFiles(t, transcripts, map[string]string{"2022/new.md": "sastrugi interview"})
	os.Remove(filepath.Join(transcripts, "2019", "katz.md"))
	age(t, notes, "2019/a.md")
	age(t, transcripts, "2022/new.md")

	ch, err := idx.Update(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Changes{Added: 1, Changed: 1, Removed: 1}); !reflect.DeepEqual(ch, want) {
		t.Errorf("Update = %+v, want %+v", ch, want)
	}
	fresh, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sameIndex(t, idx, fresh)
}

func TestUpdateWithAFolderOffline(t *testing.T) {
	notes, transcripts := twoFolders(t)
	idx, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	unmounted := transcripts + ".away"
	if err := os.Rename(transcripts, unmounted); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, notes, map[string]string{"new.md": "permafrost again"})

	ch, err := idx.Update(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Offline) != 1 || !strings.Contains(ch.Offline[0].Error(), transcripts) || ch.Added != 1 || ch.Removed != 0 {
		t.Fatalf("Update = %+v, want one offline folder and one note added", ch)
	}
	for _, r := range idx.Search("permafrost", 0) {
		if strings.HasPrefix(r.Path, transcripts) {
			t.Errorf("search finds %s in the offline folder", r.Path)
		}
	}
	if idx.HasTag("interview") || idx.HasFolder(Folder{Root: 1, Pattern: ""}) {
		t.Error("the offline folder's notes still count for --tag or --in")
	}

	// Its notes are still there for when it comes back and are not read
	// again; only new.md, written just before the last Update, is.
	if err := os.Rename(unmounted, transcripts); err != nil {
		t.Fatal(err)
	}
	ch, err = idx.Update(nil)
	if err != nil || !reflect.DeepEqual(ch, Changes{Changed: 1}) {
		t.Fatalf("Update once back = %+v, %v; want only the new note read again", ch, err)
	}
	if got := idx.Search("interview", 0); len(got) != 2 {
		t.Errorf("found %d transcripts once back, want 2", len(got))
	}
	fresh, _ := Build([]string{notes, transcripts}, nil)
	sameIndex(t, idx, fresh)

	os.Rename(notes, notes+".away")
	os.Rename(transcripts, unmounted)
	n := len(idx.Docs)
	if _, err := idx.Update(nil); err == nil {
		t.Error("Update succeeded with every folder offline")
	}
	if len(idx.Docs) != n {
		t.Errorf("failed Update changed the index from %d to %d notes", n, len(idx.Docs))
	}
}
