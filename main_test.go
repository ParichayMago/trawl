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
