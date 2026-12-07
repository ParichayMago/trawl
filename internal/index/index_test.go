package index

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func paths(idx *Index) []string {
	var out []string
	for _, d := range idx.Docs {
		out = append(out, d.Path)
	}
	return out
}

func TestTokenize(t *testing.T) {
	got := Tokenize("# Café plans, 2019-03: buy *Bread* & tea!")
	want := []string{"café", "plans", "2019", "03", "buy", "bread", "tea"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokenize = %q, want %q", got, want)
	}
}

func TestBuildIndexesNotesOnly(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2014/a.md":           "alpha",
		"2015/b.txt":          "beta",
		"2015/c.MARKDOWN":     "gamma",
		"2015/image.png":      "not a note",
		".git/config.txt":     "hidden dir",
		"2016/.draft.md":      "hidden file",
		".obsidian/notes.md":  "hidden dir",
		"2016/deep/nested.md": "delta",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2014/a.md", "2015/b.txt", "2015/c.MARKDOWN", "2016/deep/nested.md"}
	if got := paths(idx); !reflect.DeepEqual(got, want) {
		t.Fatalf("indexed %q, want %q", got, want)
	}
}

func TestBuildReportsEverySkip(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"2014/a.md":              "alpha",
		"2015/scan.PDF":          "pdf",
		"2015/README":            "no extension",
		"2016/.draft.md":         "hidden file",
		".git/config":            "x",
		".git/objects/ab/cdef":   "x",
		".git/objects/ab/012345": "x",
		"2017/locked.md":         "secret",
	})
	if err := os.Symlink(filepath.Join(root, "2014", "a.md"), filepath.Join(root, "2017", "link.md")); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(root, "2017", "locked.md")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	canLock := true
	if f, err := os.Open(locked); err == nil {
		f.Close()
		canLock = false // running as root; permissions are not enforced
	}

	var skips []Skip
	idx, err := Build([]string{root}, func(s Skip) { skips = append(skips, s) })
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]Skip)
	total := 0
	for _, s := range skips {
		rel, _ := filepath.Rel(root, s.Path)
		got[filepath.ToSlash(rel)] = s
		total += s.Files
	}

	want := map[string]struct {
		reason string
		files  int
		dir    bool
	}{
		".git":           {"hidden folder, 3 files inside", 3, true},
		"2015/README":    {"no file extension", 1, false},
		"2015/scan.PDF":  {"not a note type (.PDF)", 1, false},
		"2016/.draft.md": {"hidden file", 1, false},
		"2017/link.md":   {"symbolic link, not followed", 1, false},
	}
	if canLock {
		want["2017/locked.md"] = struct {
			reason string
			files  int
			dir    bool
		}{"cannot read", 1, false}
	}
	if len(got) != len(want) {
		t.Errorf("got %d skips, want %d: %+v", len(got), len(want), skips)
	}
	for rel, w := range want {
		s, ok := got[rel]
		if !ok {
			t.Errorf("%s was not reported as skipped", rel)
			continue
		}
		if s.Reason != w.reason || s.Files != w.files || s.Dir != w.dir {
			t.Errorf("%s: got %+v, want reason %q, files %d, dir %v", rel, s, w.reason, w.files, w.dir)
		}
		if (rel == "2017/locked.md") != (s.Err != nil) {
			t.Errorf("%s: Err = %v", rel, s.Err)
		}
	}

	// Indexed notes plus skipped files account for every regular file, as
	// "find -type f" counts them (the symlink is not a regular file).
	if n := len(idx.Docs) + total - 1; n != 8 {
		t.Errorf("indexed %d + skipped %d files, want 8 regular files in total", len(idx.Docs), total-1)
	}
}

func TestBuildRejectsFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build([]string{f}, nil); err == nil {
		t.Fatal("Build on a file succeeded, want error")
	}
}

func TestSearchRanking(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"once.md":    "garden notes. tomato seedlings today, plus some other things to remember later",
		"often.md":   "Tomato tomato tomato. Tomato harvest.",
		"both.md":    "tomato and basil in the garden",
		"nothing.md": "meeting about the budget",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}

	got := idx.Search("tomato", 0)
	if len(got) != 3 {
		t.Fatalf("got %d results, want 3: %v", len(got), got)
	}
	if filepath.Base(got[0].Path) != "often.md" {
		t.Errorf("best match for tomato = %s, want often.md", got[0].Path)
	}

	got = idx.Search("Tomato BASIL", 0)
	if filepath.Base(got[0].Path) != "both.md" {
		t.Errorf("best match for tomato basil = %s, want both.md", got[0].Path)
	}
	if !filepath.IsAbs(got[0].Path) {
		t.Errorf("result path %s is not absolute", got[0].Path)
	}

	if got := idx.Search("tomato", 2); len(got) != 2 {
		t.Errorf("limit 2 returned %d results", len(got))
	}
	if got := idx.Search("zucchini", 0); len(got) != 0 {
		t.Errorf("unknown word returned %v", got)
	}
}

func TestSearchNotesWithAllWordsComeFirst(t *testing.T) {
	root := t.TempDir()
	transcript := strings.Repeat("so we were talking about sleep and meals ", 300) +
		"the liver has its own clock and food is a zeitgeber for it " +
		strings.Repeat("so we were talking about sleep and meals ", 300)
	writeFiles(t, root, map[string]string{
		"2021/zeitgeber.md":   "# Zeitgeber\nZeitgeber: light is the main zeitgeber.",
		"2022/transcript.txt": transcript,
		"2023/liver.md":       "liver liver liver",
		"2024/other.md":       "nothing relevant here",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{"zeitgeber liver", "zeitgeber liver tundra"} {
		got := idx.Search(query, 0)
		if len(got) != 3 {
			t.Fatalf("%q: got %d results, want 3: %v", query, len(got), got)
		}
		if filepath.Base(got[0].Path) != "transcript.txt" || got[0].Matched != 2 {
			t.Errorf("%q: first result = %s (%d words), want transcript.txt with 2", query, got[0].Path, got[0].Matched)
		}
		if got[1].Matched != 1 || got[2].Matched != 1 {
			t.Errorf("%q: later results matched %d and %d words, want 1 each", query, got[1].Matched, got[2].Matched)
		}
	}
}

func TestSearchRepeatedQueryWordCountsOnce(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.md": "tax return", "b.md": "other"})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	one := idx.Search("tax", 0)[0].Score
	two := idx.Search("tax tax", 0)[0].Score
	if one != two {
		t.Errorf("score for \"tax tax\" = %v, want %v", two, one)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"2020/x.md": "hello world", "2021/y.txt": "hello again"})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sub", "dir", "index.gob")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"hello", `"hello world"`} {
		if !reflect.DeepEqual(idx.Search(q, 0), loaded.Search(q, 0)) {
			t.Fatalf("loaded index gives different results for %s", q)
		}
	}
	if got := loaded.Search(`"hello world"`, 0); len(got) != 1 {
		t.Errorf("loaded index found %d notes with the phrase, want 1", len(got))
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("index dir has %d entries, want only the index", len(entries))
	}
}

func TestLoadMissing(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "none.gob"))
	if !errors.Is(err, ErrNoIndex) {
		t.Fatalf("Load missing = %v, want ErrNoIndex", err)
	}
}

func TestSnippet(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	body := "# Title\n\nnothing here\n   We planted Tomatoes and tomato seeds.  \nmore tomato\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Snippet(p, "tomato", 0); n != 4 || got != "We planted Tomatoes and tomato seeds." {
		t.Errorf("Snippet = %d, %q; want line 4, the planting line", n, got)
	}
	if _, got := Snippet(p, "tomato", 10); got != "…tomato…" {
		t.Errorf("short Snippet = %q, want %q", got, "…tomato…")
	}
	if n, got := Snippet(p, "absent", 0); n != 0 || got != "" {
		t.Errorf("Snippet for absent word = %d, %q", n, got)
	}
	if n, _ := Snippet(filepath.Join(t.TempDir(), "gone.md"), "tomato", 0); n != 0 {
		t.Errorf("Snippet for missing file = line %d, want 0", n)
	}
}

func TestSnippetPrefersLineWithMostQueryWords(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reading.md")
	body := "# Permafrost\n" +
		"Permafrost, permafrost, permafrost everywhere.\n" +
		"\n" +
		"Notes on the book.\n" +
		"Roads buckle where the permafrost thaws\n" +
		"Later: roads and permafrost again.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Snippet(p, "permafrost roads", 100); n != 5 || got != "Roads buckle where the permafrost thaws" {
		t.Errorf("Snippet = %d, %q; want line 5, the roads line", n, got)
	}
	if n, _ := Snippet(p, "permafrost", 100); n != 1 {
		t.Errorf("single-word Snippet = line %d, want the first match, line 1", n)
	}
	if n, _ := Snippet(p, "permafrost roads tundra", 100); n != 5 {
		t.Errorf("Snippet with an unmatched word = line %d, want 5", n)
	}
}

func TestSnippetLongLineKeepsSeveralMatchesInView(t *testing.T) {
	filler := strings.Repeat("and so on ", 100)
	p := filepath.Join(t.TempDir(), "transcript.txt")
	line := filler + "roads buckle where the permafrost thaws " + filler
	if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, got := Snippet(p, "permafrost roads", 60)
	if !strings.Contains(got, "roads buckle where the permafrost thaws") {
		t.Errorf("Snippet = %q, want both words in view", got)
	}
}

func TestSnippetLineNumberWithCRLF(t *testing.T) {
	p := filepath.Join(t.TempDir(), "win.txt")
	if err := os.WriteFile(p, []byte("one\r\ntwo\r\n\r\nthe zeitgeber\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Snippet(p, "zeitgeber", 0); n != 4 || got != "the zeitgeber" {
		t.Errorf("Snippet = %d, %q; want 4, %q", n, got, "the zeitgeber")
	}
}

func TestSnippetLongLineShowsMatch(t *testing.T) {
	filler := strings.Repeat("speaker one said something about sleep ", 200)
	cases := []struct {
		name, line, prefix, suffix string
	}{
		{"middle", filler + "the Zeitgeber, light, " + filler, "…", "…"},
		{"start", "Zeitgeber, light, " + filler, "Zeitgeber", "…"},
		{"end", filler + "and finally the zeitgeber.", "…", "zeitgeber."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "transcript.txt")
			if err := os.WriteFile(p, []byte("# Transcript\n"+c.line+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			n, got := Snippet(p, "zeitgeber", 100)
			if n != 2 {
				t.Errorf("line = %d, want 2", n)
			}
			if !strings.Contains(strings.ToLower(got), "zeitgeber") {
				t.Fatalf("Snippet = %q, want it to show zeitgeber", got)
			}
			if n := utf8.RuneCountInString(got); n > 100 {
				t.Errorf("Snippet is %d runes, want at most 100: %q", n, got)
			}
			if !strings.HasPrefix(got, c.prefix) || !strings.HasSuffix(got, c.suffix) {
				t.Errorf("Snippet = %q, want prefix %q and suffix %q", got, c.prefix, c.suffix)
			}
			// Cut edges fall on word boundaries, so every word shown is whole.
			whole := make(map[string]bool)
			for _, w := range Tokenize(c.line) {
				whole[w] = true
			}
			for _, w := range Tokenize(got) {
				if !whole[w] {
					t.Errorf("Snippet %q has partial word %q", got, w)
				}
			}
		})
	}
}

func TestParseQuery(t *testing.T) {
	got := parseQuery(`Ice "ice  Core" greenland "ice core" ice "" "unclosed phrase`)
	want := []term{
		{words: []string{"ice"}},
		{words: []string{"ice", "core"}, required: true},
		{words: []string{"greenland"}},
		{words: []string{"unclosed", "phrase"}, required: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseQuery = %+v, want %+v", got, want)
	}
}

func TestSearchPhrase(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"apart.md":    "Ice on the pond. Core workout. Ice again, core again.",
		"together.md": "Field season notes: we drilled an ice core near the camp, then packed up and flew home after a long week.",
		"hyphen.md":   "The Ice-Core archive in Greenland",
		"wrapped.md":  "the deepest ice\ncore ever drilled",
		"reversed.md": "core ice",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(rs []Result) []string {
		var out []string
		for _, r := range rs {
			out = append(out, filepath.Base(r.Path))
		}
		return out
	}

	if got := idx.Search("ice core", 0); len(got) != 5 {
		t.Errorf("loose words matched %v, want all 5 notes", names(got))
	}

	got := names(idx.Search(`"ice core"`, 0))
	sort.Strings(got)
	if want := []string{"hyphen.md", "together.md", "wrapped.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("phrase matched %v, want %v", got, want)
	}

	got = names(idx.Search(`"ice core" greenland`, 0))
	if len(got) != 3 || got[0] != "hyphen.md" {
		t.Errorf("phrase plus word = %v, want hyphen.md first of 3", got)
	}

	if got := idx.Search(`"core workout" "ice core"`, 0); len(got) != 0 {
		t.Errorf("two phrases no note has together matched %v", names(got))
	}
	if got := idx.Search(`"ice cream" ice`, 0); len(got) != 0 {
		t.Errorf("missing phrase matched %v", names(got))
	}
}

func TestSnippetShowsPhrase(t *testing.T) {
	p := filepath.Join(t.TempDir(), "field.md")
	body := "Ice on the pond; core workout after.\n" +
		"We drilled an ice core today.\n" +
		"Later the deepest ice\n" +
		"core of the season.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, got := Snippet(p, `"ice core"`, 0); n != 2 || got != "We drilled an ice core today." {
		t.Errorf("Snippet = %d, %q; want line 2, the drilling line", n, got)
	}
	if _, got := Snippet(p, `"ice core"`, 16); got != "…an ice core…" {
		t.Errorf("short Snippet = %q, want %q", got, "…an ice core…")
	}
	if n, _ := Snippet(p, `"ice core" pond`, 0); n != 2 {
		t.Errorf("Snippet for phrase plus word = line %d, want 2, the line with the phrase", n)
	}
	if n, _ := Snippet(p, `"deepest ice core"`, 0); n != 3 {
		t.Errorf("Snippet for a phrase across lines = line %d, want 3, where it starts", n)
	}
}

func TestParseQuerySigns(t *testing.T) {
	got := parseQuery(`+Permafrost roads -methane -"ice core" +e-mail - + permafrost -methane`)
	want := []term{
		{words: []string{"permafrost"}, required: true},
		{words: []string{"roads"}},
		{words: []string{"methane"}, excluded: true},
		{words: []string{"ice", "core"}, excluded: true},
		{words: []string{"e", "mail"}, required: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseQuery = %+v, want %+v", got, want)
	}
	if Searchable("-methane -\"ice core\"") || !Searchable("-methane roads") {
		t.Error("Searchable should need at least one term that isn't ruled out")
	}
}

func TestSearchRequiredAndExcluded(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"both.md":     "Roads buckle where the permafrost thaws.",
		"methane.md":  "Permafrost thaw releases methane and cracks roads.",
		"frost.md":    "Permafrost permafrost permafrost.",
		"roads.md":    "Roads, roads, roads.",
		"icecore.md":  "Permafrost roads near the ice core site.",
		"iceapart.md": "Permafrost roads; ice on one, core samples on the other.",
	})
	idx, err := Build([]string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(q string) []string {
		var out []string
		for _, r := range idx.Search(q, 0) {
			out = append(out, filepath.Base(r.Path))
		}
		sort.Strings(out)
		return out
	}
	for q, want := range map[string][]string{
		"permafrost roads":                     {"both.md", "frost.md", "iceapart.md", "icecore.md", "methane.md", "roads.md"},
		"+permafrost +roads":                   {"both.md", "iceapart.md", "icecore.md", "methane.md"},
		"+permafrost +roads -methane":          {"both.md", "iceapart.md", "icecore.md"},
		`+permafrost +roads -"ice core"`:       {"both.md", "iceapart.md", "methane.md"},
		"permafrost -roads":                    {"frost.md"},
		"+roads -permafrost":                   {"roads.md"},
		"+permafrost +roads -methane -thaws":   {"iceapart.md", "icecore.md"},
		"+permafrost +glacier":                 nil,
		"-methane":                             nil,
		"+permafrost +roads -methane -methane": {"both.md", "iceapart.md", "icecore.md"},
	} {
		if got := names(q); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", q, got, want)
		}
	}

	// Loose words still rank notes that have them above those that don't.
	got := idx.Search("+roads permafrost -methane", 0)
	if len(got) != 4 || filepath.Base(got[3].Path) != "roads.md" || got[3].Matched != 1 {
		t.Errorf("+roads permafrost -methane = %v, want roads.md last of 4", got)
	}
}

func TestSnippetIgnoresExcludedWords(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	body := "Permafrost and roads and methane.\nJust roads here.\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, _ := Snippet(p, "roads -methane", 0); n != 1 {
		t.Errorf("Snippet = line %d, want 1, the first line with roads", n)
	}
	if n, _ := Snippet(p, "permafrost +roads", 0); n != 1 {
		t.Errorf("Snippet with +roads = line %d, want 1", n)
	}
	if n, _ := Snippet(p, "-roads", 0); n != 0 {
		t.Errorf("Snippet for only an excluded word = line %d, want 0", n)
	}
}
