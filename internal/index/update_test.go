package index

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// age sets the modification time of the named files under root, or of every
// file if none is named, to an hour ago, too long ago for Update to suspect
// that an edit went unnoticed.
func age(t *testing.T, root string, names ...string) {
	t.Helper()
	past := time.Now().Add(-time.Hour)
	if len(names) == 0 {
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				rel, _ := filepath.Rel(root, p)
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	for _, name := range names {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(name)), past, past); err != nil {
			t.Fatal(err)
		}
	}
}

// sameIndex fails unless a and b hold the same notes with the same words,
// whatever order the notes are numbered in.
func sameIndex(t *testing.T, a, b *Index) {
	t.Helper()
	type entry struct {
		Doc       Doc
		Words     map[string][]int32
		TitleWord map[string][]int32
	}
	flatten := func(idx *Index) map[string]entry {
		out := make(map[string]entry)
		for id, d := range idx.Docs {
			e := entry{Doc: d, Words: map[string][]int32{}, TitleWord: map[string][]int32{}}
			for w, ps := range idx.Words {
				if i := ps.find(int32(id)); i >= 0 {
					e.Words[w] = ps.positions(i)
				}
			}
			for w, ps := range idx.TitleWords {
				if i := ps.find(int32(id)); i >= 0 {
					e.TitleWord[w] = ps.positions(i)
				}
			}
			out[idx.Path(d)] = e
		}
		return out
	}
	if got, want := flatten(a), flatten(b); !reflect.DeepEqual(got, want) {
		t.Errorf("updated index differs from a fresh build:\n got %+v\nwant %+v", got, want)
	}
	if a.TotalLen != b.TotalLen || a.TitleLen != b.TitleLen {
		t.Errorf("lengths = %d, %d; want %d, %d", a.TotalLen, a.TitleLen, b.TotalLen, b.TitleLen)
	}
	if len(a.Words) != len(b.Words) || len(a.TitleWords) != len(b.TitleWords) {
		t.Errorf("updated index has %d words and %d title words, want %d and %d", len(a.Words), len(a.TitleWords), len(b.Words), len(b.TitleWords))
	}
}

func TestUpdateReadsOnlyWhatChanged(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"a.md":         "# Alpha\nglacier ice core drilling",
		"b.md":         "# Beta\nmorning dentist appointment",
		"c/deleted.md": "# Gone\nmorning glacier walk",
		"c/keep.txt":   "permafrost roads and methane",
		"d/gone.md":    "lisbon trip",
		"e.md":         "# Echo\nglacier echo",
	})
	age(t, root)
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}

	writeFiles(t, root, map[string]string{
		"b.md":         "# Beta\nmorning dentist appointment, then floss",
		"new/fresh.md": "# Fresh\nsastrugi on the glacier",
	})
	os.Remove(filepath.Join(root, "c", "deleted.md"))
	os.RemoveAll(filepath.Join(root, "d"))
	age(t, root, "b.md", "new/fresh.md")

	ch, err := idx.Update(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Changes{Added: 1, Changed: 1, Removed: 2}); !reflect.DeepEqual(ch, want) {
		t.Errorf("Update = %+v, want %+v", ch, want)
	}
	fresh, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sameIndex(t, idx, fresh)

	for q, want := range map[string][]string{
		"floss":      {"b.md"},
		"sastrugi":   {"new/fresh.md"},
		"lisbon":     nil,
		"glacier":    {"a.md", "e.md", "new/fresh.md"},
		`"ice core"`: {"a.md"},
		"morning":    {"b.md"},
	} {
		var got []string
		for _, r := range idx.Search(q, 0) {
			rel, _ := filepath.Rel(root, r.Path)
			got = append(got, filepath.ToSlash(rel))
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Search(%s) = %v, want %v", q, got, want)
		}
	}
	if got := idx.SearchTitles("gone", 0); len(got) != 0 {
		t.Errorf("title search still finds the deleted note: %v", got)
	}

	if ch, err := idx.Update(nil); err != nil || ch.Any() {
		t.Errorf("second Update = %+v, %v; want no changes", ch, err)
	}
}

func TestUpdateSurvivesSaveAndLoad(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"x.md": "hello world", "y.md": "hello again"})
	age(t, root)
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "index.gob")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(root, "x.md"))
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := loaded.Update(nil); err != nil || !reflect.DeepEqual(ch, Changes{Removed: 1}) {
		t.Fatalf("Update after Load = %+v, %v", ch, err)
	}
	if got := loaded.Search("hello", 0); len(got) != 1 || filepath.Base(got[0].Path) != "y.md" {
		t.Errorf("Search(hello) = %v, want only y.md", got)
	}
}

func TestUpdateRereadsNotesModifiedAroundTheLastScan(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"x.md": "one cat"})
	p := filepath.Join(root, "x.md")
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// An edit that keeps the size and, on a coarse file system, the time.
	info, _ := os.Stat(p)
	if err := os.WriteFile(p, []byte("one dog"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, info.ModTime(), info.ModTime())
	if _, err := idx.Update(nil); err != nil {
		t.Fatal(err)
	}
	if got := idx.Search("dog", 0); len(got) != 1 {
		t.Errorf("Search(dog) found %d notes, want 1", len(got))
	}
}

func TestUpdateWithoutNotesFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "notes")
	writeFiles(t, root, map[string]string{"x.md": "hello"})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(root)
	if _, err := idx.Update(nil); err == nil {
		t.Fatal("Update succeeded without the notes folder")
	}
	if len(idx.Docs) != 1 {
		t.Errorf("failed Update left %d notes, want 1", len(idx.Docs))
	}
}

func TestUpdateOnUnreadableNotesFolder(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"x.md": "hello", "sub/y.md": "hello"})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"z.md": "hello there"})
	if err := os.Chmod(root, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0o755)
	if _, err := os.ReadDir(root); err == nil {
		t.Skip("permissions are not enforced here")
	}
	if _, err := idx.Update(nil); err == nil {
		t.Fatal("Update succeeded on an unreadable notes folder")
	}
	sameIndex(t, idx, before)
}
