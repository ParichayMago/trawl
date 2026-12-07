package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndexThenSearch(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"2013/trip.md":   "Trip to Lisbon. Lisbon was sunny.",
		"2024/ideas.txt": "ideas for the garden\nmaybe visit Lisbon again",
	} {
		p := filepath.Join(notes, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")

	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Indexed 2 notes") {
		t.Errorf("index output = %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"search", "lisbon", "--index", indexFile, "-n", "1"}, &out, &errOut); code != 0 {
		t.Fatalf("search exit %d: %s", code, errOut.String())
	}
	got := out.String()
	if !strings.Contains(got, filepath.Join(notes, "2013", "trip.md")+":1\n") || strings.Contains(got, "ideas.txt") {
		t.Errorf("search output = %q, want only trip.md", got)
	}
	if !strings.Contains(got, "Trip to Lisbon. Lisbon was sunny.") {
		t.Errorf("search output missing snippet: %q", got)
	}
}

func TestIndexSkippedFlag(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"2013/trip.md":          "Trip to Lisbon.",
		"2013/photo.jpg":        "jpeg",
		".obsidian/app.json":    "{}",
		".obsidian/themes/a.md": "theme",
	} {
		p := filepath.Join(notes, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")

	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	if got := out.String(); !strings.Contains(got, "Skipped 3 files; add --skipped to see which and why.") || strings.Contains(got, "photo.jpg") {
		t.Errorf("plain index output = %q", got)
	}

	out.Reset()
	if code := run([]string{"index", notes, "--skipped", "--index", indexFile}, &out, &errOut); code != 0 {
		t.Fatalf("index --skipped exit %d: %s", code, errOut.String())
	}
	got := out.String()
	for _, want := range []string{
		filepath.Join(notes, ".obsidian") + "/: hidden folder, 2 files inside\n",
		filepath.Join(notes, "2013", "photo.jpg") + ": not a note type (.jpg)\n",
		"Indexed 1 note from",
		"Skipped 3 files.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("index --skipped output missing %q:\n%s", want, got)
		}
	}
}

func TestDefaultIndexUsesEnvThenCache(t *testing.T) {
	t.Setenv("TRAWL_INDEX", "/somewhere/else.gob")
	if got := defaultIndexPath(); got != "/somewhere/else.gob" {
		t.Errorf("with TRAWL_INDEX, default = %s", got)
	}
	t.Setenv("TRAWL_INDEX", "")
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip("no user cache dir")
	}
	if got, want := defaultIndexPath(), filepath.Join(cache, "trawl", "index.gob"); got != want {
		t.Errorf("default = %s, want %s", got, want)
	}
}

func TestSearchWithoutIndex(t *testing.T) {
	var out, errOut bytes.Buffer
	missing := filepath.Join(t.TempDir(), "none.gob")
	if code := run([]string{"search", "--index", missing, "x"}, &out, &errOut); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "trawl index DIR") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestParseInterspersedStopsAtDoubleDash(t *testing.T) {
	var out, errOut bytes.Buffer
	// "-n" after "--" is a search word, not a flag, so the only error is the missing index.
	code := run([]string{"search", "--index", filepath.Join(t.TempDir(), "x"), "--", "-n", "word"}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "no index") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}

func TestSearchQuotedPhrase(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"apart.md":    "Ice on the pond. Core workout. Ice again, core again.",
		"together.md": "Field season notes: we drilled an ice core near the camp, then flew home.",
	} {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}

	// The shell turns `trawl search "ice core"` into one argument without quotes;
	// quotes typed inside an argument reach trawl as they are.
	for _, args := range [][]string{{"ice core"}, {`"ice core"`}, {`"ice`, `core"`}} {
		out.Reset()
		errOut.Reset()
		if code := run(append([]string{"search", "--index", indexFile}, args...), &out, &errOut); code != 0 {
			t.Fatalf("search %q exit %d: %s", args, code, errOut.String())
		}
		if got := out.String(); !strings.Contains(got, "together.md:1\n") || strings.Contains(got, "apart.md") {
			t.Errorf("search %q output = %q, want only together.md", args, got)
		}
	}

	out.Reset()
	if code := run([]string{"search", "--index", indexFile, "ice", "core"}, &out, &errOut); code != 0 {
		t.Fatalf("search ice core exit %d: %s", code, errOut.String())
	}
	if got := out.String(); !strings.Contains(got, "apart.md") || !strings.Contains(got, "together.md") {
		t.Errorf("unquoted search output = %q, want both notes", got)
	}
}

func TestSearchRequiredAndExcludedWords(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"both.md":    "Roads buckle where the permafrost thaws.",
		"methane.md": "Permafrost thaw releases methane and cracks roads.",
		"frost.md":   "Permafrost only.",
		"icecore.md": "Permafrost roads near the ice core site.",
	} {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}

	search := func(args ...string) (int, string, string) {
		out.Reset()
		errOut.Reset()
		code := run(append([]string{"search", "--index", indexFile}, args...), &out, &errOut)
		return code, out.String(), errOut.String()
	}
	has := func(got string, names ...string) bool {
		n := 0
		for _, name := range []string{"both.md", "methane.md", "frost.md", "icecore.md"} {
			if strings.Contains(got, name) {
				n++
			}
		}
		for _, name := range names {
			if !strings.Contains(got, name) {
				return false
			}
		}
		return n == len(names)
	}

	// -methane comes between flags, so it must not be taken for one; the
	// shell hands -"ice core" over as "-ice core".
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"+permafrost", "-n", "5", "+roads", "-methane"}, []string{"both.md", "icecore.md"}},
		{[]string{"+permafrost", "+roads", "-ice core"}, []string{"both.md", "methane.md"}},
		{[]string{"permafrost", "-roads"}, []string{"frost.md"}},
	} {
		code, got, stderr := search(c.args...)
		if code != 0 || !has(got, c.want...) {
			t.Errorf("search %q: exit %d, output %q, stderr %q; want only %v", c.args, code, got, stderr, c.want)
		}
	}

	if code, _, stderr := search("-methane"); code != 2 || !strings.Contains(stderr, "not only ones to leave out") {
		t.Errorf("search -methane: exit %d, stderr %q; want 2 and an explanation", code, stderr)
	}
	if code, _, _ := search("-h"); code != 2 {
		t.Errorf("search -h: exit %d, want 2 with flag help", code)
	}
}

func TestSearchTitlesFlag(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"xenon.md":         "# Xenon pitch\nSee the ice core notes. Ice core, ice core, ice core.",
		"drilling.md":      "---\ntitle: Ice core drilling\n---\nWe went to Greenland.",
		"Ice core list.md": "1. first",
	} {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	out.Reset()
	if code := run([]string{"search", "ice core", "--index", indexFile, "--title"}, &out, &errOut); code != 0 {
		t.Fatalf("search --title exit %d: %s", code, errOut.String())
	}
	got := out.String()
	if strings.Contains(got, "xenon.md") {
		t.Errorf("title search listed the note that only mentions ice core in its text:\n%s", got)
	}
	if !strings.Contains(got, filepath.Join(notes, "drilling.md")+":2\n        title: Ice core drilling\n") {
		t.Errorf("title search should show drilling.md with its title line:\n%s", got)
	}
	if !strings.Contains(got, filepath.Join(notes, "Ice core list.md")+"\n") {
		t.Errorf("title search should list Ice core list.md by its file name:\n%s", got)
	}
}
