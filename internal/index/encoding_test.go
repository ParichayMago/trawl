package index

import (
	"encoding/gob"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"ascii", []byte("plain text"), "plain text"},
		{"utf8", []byte("Brief an Annika Müller, Besançon"), "Brief an Annika Müller, Besançon"},
		{"utf8 bom", []byte("\xEF\xBB\xBFTitle"), "Title"},
		{"latin1", []byte("Brief an Annika M\xFCller, Besan\xE7on"), "Brief an Annika Müller, Besançon"},
		{"latin1 upper half", []byte("\xC4\xD6\xDC\xDF\xE9\xF1\xFF"), "ÄÖÜßéñÿ"},
		{"windows-1252", []byte("\x93Caf\xE9\x94 \x96 5\x80 \x85"), "“Café” – 5€ …"},
	}
	for _, c := range cases {
		if got := decode(c.in); got != c.want {
			t.Errorf("%s: decode = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLatin1NoteIsSearchable(t *testing.T) {
	root := t.TempDir()
	body := "Brief an Annika M\xFCller, Besan\xE7on\n\nLiebe Annika,\nviele Gr\xFC\xDFe aus Besan\xE7on.\n"
	if err := os.MkdirAll(filepath.Join(root, "2017"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "2017", "brief.txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"Müller", "müller", "Besançon", "Grüße"} {
		if got := idx.Search(q, 0); len(got) != 1 || got[0].Path != p {
			t.Errorf("search %q = %v, want the Latin-1 note", q, got)
		}
	}
	if n, got := Snippet(p, "Müller", 100); n != 1 || got != "Brief an Annika Müller, Besançon" {
		t.Errorf("Snippet = %d, %q", n, got)
	}
}

func TestLoadRejectsOlderIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.gob")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// The layout of indexes before version 3.
	type posting struct{ Doc, Count int32 }
	type oldIndex struct {
		Version  int
		Root     string
		Docs     []Doc
		Postings map[string][]posting
		TotalLen int64
	}
	old := oldIndex{Version: 2, Docs: []Doc{{Path: "a.md", Length: 1}}, Postings: map[string][]posting{"a": {{0, 1}}}, TotalLen: 1}
	if err := gob.NewEncoder(f).Encode(&old); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "run trawl index again") {
		t.Errorf("Load of version 2 index = %v, want a rebuild message", err)
	}
}
