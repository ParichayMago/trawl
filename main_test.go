package main

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"trawl/internal/index"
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

func TestSearchTagFlag(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"a.md": "---\ntitle: Talk with Ana\ndate: 2021-05-01\ntags: [interview, glaciology]\n---\nPermafrost and roads.",
		"b.md": "---\ntags:\n  - interview\n---\n# Bo on sea ice\nNothing frozen here.",
		"c.md": "---\ntags: [glaciology]\n---\nPermafrost permafrost.",
		"d.md": "---\ntags: [interview]\ndate: 2019-02-03\n---\njust text",
	} {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mtime := time.Date(2022, 7, 8, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(notes, "b.md"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		name := filepath.Join(notes, fmt.Sprintf("z%02d.md", i))
		if err := os.WriteFile(name, []byte("---\ntags: [bulk]\n---\nfiller"), 0o644); err != nil {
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

	code, got, stderr := search("permafrost", "--tag", "interview")
	if code != 0 || !strings.Contains(got, "a.md:6\n") || strings.Contains(got, "c.md") {
		t.Errorf("permafrost --tag interview: exit %d, output %q, stderr %q; want only a.md", code, got, stderr)
	}

	// With no words, every tagged note is listed oldest first, with its date
	// in place of a score and its title line.
	code, got, stderr = search("--tag", "interview")
	want := "2019-02-03  " + filepath.Join(notes, "d.md") + "\n" +
		"2021-05-01  " + filepath.Join(notes, "a.md") + ":2\n        title: Talk with Ana\n" +
		"2022-07-08  " + filepath.Join(notes, "b.md") + ":5\n        # Bo on sea ice\n"
	if code != 0 || got != want {
		t.Errorf("--tag interview: exit %d, stderr %q, output\n%s\nwant\n%s", code, stderr, got, want)
	}

	if _, got, _ = search("--tag", "bulk"); strings.Count(got, ".md") != 12 {
		t.Errorf("--tag bulk listed %d notes, want all 12 despite the default -n", strings.Count(got, ".md"))
	}
	if _, got, _ = search("--tag", "bulk", "-n", "3"); strings.Count(got, ".md") != 3 {
		t.Errorf("--tag bulk -n 3 listed %d notes, want 3", strings.Count(got, ".md"))
	}
	if code, got, _ = search("--tag", "interview", "--tag", "glaciology"); code != 0 || strings.Count(got, ".md") != 1 {
		t.Errorf("two tags: exit %d, output %q; want only a.md", code, got)
	}
	if code, got, _ = search("--tag", "interview", "-frozen"); code != 0 || strings.Contains(got, "b.md") || strings.Count(got, ".md") != 2 {
		t.Errorf("--tag interview -frozen: exit %d, output %q; want a.md and d.md", code, got)
	}
	if code, _, stderr = search("--tag", "interveiw"); code != 1 || !strings.Contains(stderr, `no note is tagged "interveiw"`) {
		t.Errorf("unknown tag: exit %d, stderr %q", code, stderr)
	}
}

func TestSearchDateRange(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"2019-03-12-interview-miriam-katz-on-methane.md": "Permafrost and methane.",
		"2019-02-28-early.md":                            "Permafrost, a little early.",
		"renamed-2018-01-01.md":                          "---\ndate: 2021-12-31\n---\nPermafrost at year end.",
		"late.md":                                        "---\ndate: \"2022-01-01T09:00:00Z\"\n---\nPermafrost next year.",
		"undated.md":                                     "Permafrost with no date at all.",
		"other.md":                                       "---\ndate: 2020-06-01\n---\nNothing relevant.",
	} {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mtime := time.Date(2020, 4, 5, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(notes, "undated.md"), mtime, mtime); err != nil {
		t.Fatal(err)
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
	listed := func(got string) []string {
		var names []string
		for _, line := range strings.Split(got, "\n") {
			if i := strings.Index(line, notes); i >= 0 {
				name := filepath.Base(line[i:])
				if j := strings.LastIndex(name, ":"); j >= 0 {
					name = name[:j]
				}
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return names
	}

	code, got, stderr := search("permafrost", "--from", "2019-03", "--to", "2021")
	want := []string{"2019-03-12-interview-miriam-katz-on-methane.md", "renamed-2018-01-01.md", "undated.md"}
	if code != 0 || !reflect.DeepEqual(listed(got), want) {
		t.Errorf("permafrost from 2019-03 to 2021: exit %d, stderr %q, listed %v, want %v", code, stderr, listed(got), want)
	}
	if _, got, _ = search("permafrost", "--to", "2019-02-28"); !reflect.DeepEqual(listed(got), []string{"2019-02-28-early.md"}) {
		t.Errorf("--to 2019-02-28 listed %v", listed(got))
	}
	if _, got, _ = search("permafrost", "--from", "2022"); !reflect.DeepEqual(listed(got), []string{"late.md"}) {
		t.Errorf("--from 2022 listed %v", listed(got))
	}

	// With no words, every note in the span is listed, oldest first.
	code, got, _ = search("--from", "2020", "--to", "2020")
	wantOut := "2020-04-05  " + filepath.Join(notes, "undated.md") + "\n" +
		"2020-06-01  " + filepath.Join(notes, "other.md") + "\n"
	if code != 0 || got != wantOut {
		t.Errorf("listing 2020: exit %d, output\n%s\nwant\n%s", code, got, wantOut)
	}

	for _, c := range []struct{ args []string }{
		{[]string{"x", "--from", "March 2019"}},
		{[]string{"x", "--to", "2021-02-30"}},
		{[]string{"x", "--from", "2019-13"}},
		{[]string{"x", "--from", "2022", "--to", "2021"}},
	} {
		if code, _, stderr := search(c.args...); code != 2 || !strings.HasPrefix(stderr, "trawl: --") {
			t.Errorf("search %q: exit %d, stderr %q; want 2 and a date error", c.args, code, stderr)
		}
	}
}

func TestSearchInFolder(t *testing.T) {
	notes := t.TempDir()
	for _, name := range []string{"2019/a.md", "2019/interviews/b.md", "2019/drafts/c.md", "2020/drafts/d.md", "2020/e.md"} {
		p := filepath.Join(notes, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("permafrost"), 0o644); err != nil {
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
	count := func(s string) int { return strings.Count(s, ".md") }

	if code, got, stderr := search("permafrost", "--in", "2019/interviews"); code != 0 || count(got) != 1 || !strings.Contains(got, "b.md") {
		t.Errorf("--in 2019/interviews: exit %d, output %q, stderr %q", code, got, stderr)
	}
	if code, got, _ := search("permafrost", "--in", filepath.Join(notes, "2019")); code != 0 || count(got) != 3 {
		t.Errorf("--in with an absolute path: exit %d, output %q", code, got)
	}
	if code, got, _ := search("--in", "*/drafts"); code != 0 || count(got) != 2 {
		t.Errorf("listing --in */drafts: exit %d, output %q", code, got)
	}
	code, _, stderr := search("permafrost", "--in", "drafts")
	if code != 1 || !strings.Contains(stderr, "no notes under drafts") || !strings.Contains(stderr, "--in '**/drafts'") {
		t.Errorf("--in drafts: exit %d, stderr %q; want a hint about **/drafts", code, stderr)
	}
	if code, _, stderr := search("permafrost", "--in", t.TempDir()); code != 2 || !strings.Contains(stderr, "not inside the notes folder") {
		t.Errorf("--in outside the notes: exit %d, stderr %q", code, stderr)
	}
}

func TestSearchPrefixWithLimits(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"2019/interviews/2019-03-12-katz.md": "---\ntags: [interview]\n---\nGlaciers and permafrost.",
		"2019/2019-05-01-glacier.md":         "---\ntags: [field]\n---\nThe glacier.",
		"2021/interviews/2021-02-02-lee.md":  "---\ntags: [interview]\n---\nGlaciology, ice coring.",
		"2022/2022-01-01-other.md":           "---\ntags: [interview]\n---\nNothing.",
	} {
		p := filepath.Join(notes, filepath.FromSlash(name))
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
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"glaci*"}, []string{"katz", "glacier", "lee"}},
		{[]string{"glaci*", "--tag", "interview"}, []string{"katz", "lee"}},
		{[]string{"glaci*", "--from", "2020", "--to", "2021"}, []string{"lee"}},
		{[]string{"glaci*", "--in", "*/interviews", "-n", "5"}, []string{"katz", "lee"}},
		{[]string{"ice cor*"}, []string{"lee"}},
		{[]string{"--tag", "interview", "-glaci*"}, []string{"other"}},
	} {
		out.Reset()
		errOut.Reset()
		code := run(append([]string{"search", "--index", indexFile}, c.args...), &out, &errOut)
		got := out.String()
		if code != 0 || strings.Count(got, ".md") != len(c.want) {
			t.Errorf("search %q: exit %d, stderr %q, output %q; want %v", c.args, code, errOut.String(), got, c.want)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("search %q: output %q lacks %s", c.args, got, w)
			}
		}
	}
}

func TestSearchCatchesUpWithTheNotesFolder(t *testing.T) {
	notes := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(notes, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("2026/day.md", "Morning: dentist.")
	write("2026/old-a.md", "Morning walk by the river.")
	write("2026/old-b.md", "Morning coffee.")
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}

	write("2026/day.md", "Morning: dentist.\nEvening: sastrugi on the ridge.")
	write("2026/evening.md", "More sastrugi.")
	os.Remove(filepath.Join(notes, "2026", "old-a.md"))
	os.Remove(filepath.Join(notes, "2026", "old-b.md"))

	search := func(args ...string) (int, string) {
		out.Reset()
		errOut.Reset()
		code := run(append([]string{"search", "--index", indexFile}, args...), &out, &errOut)
		return code, out.String()
	}
	code, got := search("sastrugi")
	if code != 0 || !strings.Contains(got, filepath.Join(notes, "2026", "day.md")+":2\n") || !strings.Contains(got, "evening.md") {
		t.Fatalf("search sastrugi: exit %d, stderr %q, output %q", code, errOut.String(), got)
	}
	if code, got := search("morning"); code != 0 || strings.Contains(got, "old-") || !strings.Contains(got, "day.md") {
		t.Errorf("search morning: exit %d, output %q; want day.md only", code, got)
	}
	if errOut.Len() > 0 {
		t.Errorf("stderr = %q", errOut.String())
	}

	// Once the notes are older than the last search, a search has nothing to
	// catch up on and leaves the index file alone.
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"2026/day.md", "2026/evening.md"} {
		os.Chtimes(filepath.Join(notes, filepath.FromSlash(name)), old, old)
	}
	search("sastrugi")
	os.Chtimes(indexFile, old, old)
	if code, _ := search("sastrugi"); code != 0 {
		t.Fatalf("search sastrugi: exit %d, stderr %q", code, errOut.String())
	}
	if after, err := os.Stat(indexFile); err != nil || !after.ModTime().Equal(old) {
		t.Errorf("index rewritten by a search with nothing to catch up on")
	}
	loaded, err := index.Load(indexFile)
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := loaded.Update(nil); err != nil || ch.Any() {
		t.Errorf("saved index is not current: Update = %+v, %v", ch, err)
	}
}

func TestSearchWithoutNotesFolder(t *testing.T) {
	notes := filepath.Join(t.TempDir(), "notes")
	os.MkdirAll(notes, 0o755)
	os.WriteFile(filepath.Join(notes, "a.md"), []byte("sastrugi"), 0o644)
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	os.RemoveAll(notes)
	out.Reset()
	if code := run([]string{"search", "--index", indexFile, "sastrugi"}, &out, &errOut); code != 1 || out.Len() > 0 {
		t.Fatalf("search: exit %d, output %q", code, out.String())
	}
	if !strings.Contains(errOut.String(), "cannot read the notes folder "+notes) {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestSearchDatesNoteByYearFolderAfterAnEdit(t *testing.T) {
	notes := t.TempDir()
	p := filepath.Join(notes, "2017", "interviews", "schroedinger-cat-labs.md")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("# Cat labs\nThe box.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	then := time.Date(2017, 5, 4, 12, 0, 0, 0, time.Local)
	os.Chtimes(p, then, then)
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}

	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("Schrödinger would have liked it.\n")
	f.Close()

	out.Reset()
	if code := run([]string{"search", "--index", indexFile, "--from", "2017", "--to", "2017", "schrödinger"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), p+":3\n") {
		t.Fatalf("search: exit %d, stderr %q, output %q", code, errOut.String(), out.String())
	}
	out.Reset()
	if code := run([]string{"search", "--index", indexFile, "--in", "2017/interviews"}, &out, &errOut); code != 0 {
		t.Fatalf("listing: exit %d, stderr %q", code, errOut.String())
	}
	if want := "2017        " + p + ":1\n"; !strings.HasPrefix(out.String(), want) {
		t.Errorf("listing = %q, want it to start with %q", out.String(), want)
	}
}

func TestSearchChanged(t *testing.T) {
	notes := t.TempDir()
	now := time.Now()
	recent := now.Add(-10 * time.Minute)
	if recent.Day() != now.Day() {
		recent = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	}
	notesByAge := map[string]time.Time{
		"2017/interviews/cat-labs.md": recent,
		"2024/plan.md":                now.AddDate(0, 0, -3),
		"2024/garden.md":              now.AddDate(0, 0, -20),
	}
	bodies := map[string]string{
		"2017/interviews/cat-labs.md": "# Cat labs\nSchrödinger and the box.\n",
		"2024/plan.md":                "# Plan\nBuy a box for the cat.\n",
		"2024/garden.md":              "# Garden\nA box for seeds.\n",
	}
	for name, when := range notesByAge {
		p := filepath.Join(notes, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(bodies[name]), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, when, when)
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	at := func(name string) string {
		return notesByAge[name].Local().Format("2006-01-02 15:04") + "  " + filepath.Join(notes, filepath.FromSlash(name))
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--changed", "7d"}, at("2017/interviews/cat-labs.md") + ":1\n        # Cat labs\n" + at("2024/plan.md") + ":1\n        # Plan\n"},
		{[]string{"--changed", "1w", "box"}, at("2017/interviews/cat-labs.md") + ":2\n        Schrödinger and the box.\n" + at("2024/plan.md") + ":2\n        Buy a box for the cat.\n"},
		{[]string{"--changed", "30d", "box", "-n", "2"}, at("2017/interviews/cat-labs.md") + ":2\n        Schrödinger and the box.\n" + at("2024/plan.md") + ":2\n        Buy a box for the cat.\n"},
		{[]string{"--changed", "30d", "box", "seeds"}, at("2024/garden.md") + ":2\n        A box for seeds.\n" + at("2017/interviews/cat-labs.md") + ":2\n        Schrödinger and the box.\n" + at("2024/plan.md") + ":2\n        Buy a box for the cat.\n"},
		{[]string{"--changed", "today", "--from", "2017", "--to", "2017"}, at("2017/interviews/cat-labs.md") + ":1\n        # Cat labs\n"},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(append([]string{"search", "--index", indexFile}, c.args...), &out, &errOut); code != 0 || out.String() != c.want {
			t.Errorf("search %q: exit %d, stderr %q\n got %q\nwant %q", c.args, code, errOut.String(), out.String(), c.want)
		}
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"search", "--index", indexFile, "--changed", "week"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "--changed") {
		t.Errorf("bad --changed: exit %d, stderr %q", code, errOut.String())
	}
}

func TestSearchSeveralFolders(t *testing.T) {
	base := t.TempDir()
	notes, transcripts := filepath.Join(base, "notes"), filepath.Join(base, "transcripts")
	for name, body := range map[string]string{
		"notes/2019/roads.md":                 "Permafrost under the roads.",
		"transcripts/2019/interviews/katz.md": "Katz on permafrost and methane.",
	} {
		p := filepath.Join(base, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes, transcripts}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	if want := fmt.Sprintf("Indexed 2 notes into %s: 1 from %s, 1 from %s\n", indexFile, notes, transcripts); out.String() != want {
		t.Errorf("index output = %q, want %q", out.String(), want)
	}
	search := func(args ...string) (int, string) {
		out.Reset()
		errOut.Reset()
		return run(append([]string{"search", "--index", indexFile}, args...), &out, &errOut), out.String()
	}
	roads, katz := filepath.Join(notes, "2019", "roads.md"), filepath.Join(transcripts, "2019", "interviews", "katz.md")
	if code, got := search("permafrost"); code != 0 || !strings.Contains(got, roads+":1\n") || !strings.Contains(got, katz+":1\n") {
		t.Errorf("search permafrost: exit %d, output %q", code, got)
	}
	if code, got := search("permafrost", "--in", "2019"); code != 0 || !strings.Contains(got, roads) || !strings.Contains(got, katz) {
		t.Errorf("--in 2019: exit %d, output %q", code, got)
	}
	if code, got := search("permafrost", "--in", transcripts); code != 0 || strings.Contains(got, roads) || !strings.Contains(got, katz) {
		t.Errorf("--in %s: exit %d, output %q", transcripts, code, got)
	}

	// The transcripts are kept fresh too.
	os.WriteFile(filepath.Join(transcripts, "2020.md"), []byte("Sastrugi."), 0o644)
	if code, got := search("sastrugi"); code != 0 || !strings.Contains(got, filepath.Join(transcripts, "2020.md")) {
		t.Errorf("search sastrugi: exit %d, stderr %q, output %q", code, errOut.String(), got)
	}

	// With one folder away the other is still searched, with a warning.
	os.Rename(transcripts, transcripts+".away")
	code, got := search("permafrost")
	if code != 0 || !strings.Contains(got, roads) || strings.Contains(got, katz) {
		t.Errorf("search with transcripts away: exit %d, output %q", code, got)
	}
	if want := "trawl: cannot read the notes folder " + transcripts + ": no such file or directory; searching the other folders\n"; errOut.String() != want {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
	os.Rename(transcripts+".away", transcripts)
	if code, got := search("permafrost"); code != 0 || !strings.Contains(got, katz) || errOut.Len() > 0 {
		t.Errorf("search once back: exit %d, stderr %q, output %q", code, errOut.String(), got)
	}

	out.Reset()
	if code := run([]string{"index", "--index", indexFile, notes, filepath.Join(notes, "2019")}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "is inside") {
		t.Errorf("index of nested folders: exit %d, stderr %q", code, errOut.String())
	}
}

func TestSearchRebuildsAnUnreadableIndex(t *testing.T) {
	notes, transcripts := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(notes, "a.md"), []byte("sastrugi on the ridge"), 0o644)
	os.WriteFile(filepath.Join(transcripts, "b.md"), []byte("sastrugi again"), 0o644)
	dir := t.TempDir()

	// The layout of version 9, which kept one folder in Root and one scan
	// time, and of version 10, with several folders, both without a header.
	type doc struct {
		Path   string
		Length int
	}
	v9 := struct {
		Version int
		Root    string
		Docs    []doc
		Scanned int64
	}{9, notes, []doc{{"a.md", 4}}, 1}
	v10 := struct {
		Version int
		Roots   []string
		Docs    []doc
		Scanned []int64
	}{10, []string{notes, transcripts}, []doc{{"a.md", 4}}, []int64{1, 1}}
	encode := func(name string, v any) string {
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := gob.NewEncoder(f).Encode(v); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// A current index cut in half, and one with a byte changed in its body.
	current := filepath.Join(dir, "current.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", current, notes, transcripts}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	data, _ := os.ReadFile(current)
	half := filepath.Join(dir, "half.gob")
	os.WriteFile(half, data[:len(data)/2], 0o644)
	flipped := filepath.Join(dir, "flipped.gob")
	data[len(data)-10] ^= 0xff
	os.WriteFile(flipped, data, 0o644)

	for _, c := range []struct {
		file, problem string
		roots         []string
	}{
		{encode("v9.gob", v9), "was written by a different version of trawl", []string{notes}},
		{encode("v10.gob", v10), "was written by a different version of trawl", []string{notes, transcripts}},
		{half, "is damaged (unexpected EOF)", []string{notes, transcripts}},
		{flipped, "is damaged (checksum mismatch)", []string{notes, transcripts}},
	} {
		for i := range 2 {
			out.Reset()
			errOut.Reset()
			code := run([]string{"search", "--index", c.file, "sastrugi"}, &out, &errOut)
			if code != 0 || strings.Count(out.String(), "sastrugi") != len(c.roots) {
				t.Errorf("%s, search %d: exit %d, stderr %q, output %q", filepath.Base(c.file), i+1, code, errOut.String(), out.String())
				continue
			}
			want := ""
			if i == 0 {
				want = fmt.Sprintf("trawl: the index %s %s; building it again from %s\n", c.file, c.problem, strings.Join(c.roots, " and "))
			}
			if errOut.String() != want {
				t.Errorf("%s, search %d: stderr %q, want %q", filepath.Base(c.file), i+1, errOut.String(), want)
			}
		}
	}

	// A file that doesn't even say which folders it covers.
	junk := filepath.Join(dir, "junk.gob")
	os.WriteFile(junk, []byte("not an index"), 0o644)
	errOut.Reset()
	if code := run([]string{"search", "--index", junk, "sastrugi"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "doesn't say which folders it covers; run \"trawl index DIR...\"") {
		t.Errorf("junk index: exit %d, stderr %q", code, errOut.String())
	}
}

func TestSearchRebuildsWithAFolderOffline(t *testing.T) {
	notes, transcripts := t.TempDir(), filepath.Join(t.TempDir(), "transcripts")
	os.MkdirAll(transcripts, 0o755)
	os.WriteFile(filepath.Join(notes, "a.md"), []byte("sastrugi"), 0o644)
	os.WriteFile(filepath.Join(transcripts, "b.md"), []byte("sastrugi"), 0o644)
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"index", "--index", indexFile, notes, transcripts}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	data, _ := os.ReadFile(indexFile)
	os.WriteFile(indexFile, data[:len(data)-1], 0o644)
	os.Rename(transcripts, transcripts+".away")

	search := func() (int, string) {
		out.Reset()
		errOut.Reset()
		return run([]string{"search", "--index", indexFile, "sastrugi"}, &out, &errOut), out.String()
	}
	if code, got := search(); code != 0 || !strings.Contains(got, "a.md") || !strings.Contains(errOut.String(), "searching the other folders") {
		t.Fatalf("search with transcripts away: exit %d, stderr %q, output %q", code, errOut.String(), got)
	}
	os.Rename(transcripts+".away", transcripts)
	if code, got := search(); code != 0 || !strings.Contains(got, "a.md") || !strings.Contains(got, "b.md") || errOut.Len() > 0 {
		t.Errorf("search once back: exit %d, stderr %q, output %q", code, errOut.String(), got)
	}
}

func TestStatus(t *testing.T) {
	base := t.TempDir()
	notes, transcripts := filepath.Join(base, "notes"), filepath.Join(base, "transcripts")
	old := time.Now().Add(-time.Hour)
	for name, body := range map[string]string{
		"notes/2019/a.md":  "permafrost",
		"notes/2019/b.md":  "roads",
		"notes/c.txt":      "methane",
		"transcripts/k.md": "katz",
	} {
		p := filepath.Join(base, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		os.Chtimes(p, old, old)
	}
	indexFile := filepath.Join(t.TempDir(), "idx.gob")
	var out, errOut bytes.Buffer
	if code := run([]string{"status", "--index", indexFile}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "No index at "+indexFile) {
		t.Errorf("status without index: exit %d, output %q", code, out.String())
	}
	if code := run([]string{"index", "--index", indexFile, notes, transcripts}, &out, &errOut); code != 0 {
		t.Fatalf("index exit %d: %s", code, errOut.String())
	}
	built, _ := os.Stat(indexFile)

	status := func(now time.Time) (int, string) {
		out.Reset()
		errOut.Reset()
		return runStatus([]string{"--index", indexFile}, now, &out, &errOut), out.String()
	}
	// The times shown are local, and to the minute.
	at := func(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }
	later := time.Now().Add(3 * time.Hour)
	code, got := status(later)
	fresh, err := index.Load(indexFile)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`Index file: %s, %s, written %s (3 hours ago)

Folder%s  Notes  Last caught up
%s  %s3  %s (3 hours ago)
%s      1  %s (3 hours ago)

4 notes in 2 folders.
`, indexFile, byteSize(built.Size()), at(built.ModTime()), strings.Repeat(" ", len(transcripts)-len("Folder")),
		notes+strings.Repeat(" ", len(transcripts)-len(notes)), "    ", at(fresh.CaughtUp(0)), transcripts, at(fresh.CaughtUp(1)))
	if code != 0 || got != want {
		t.Errorf("status: exit %d\n got %q\nwant %q", code, got, want)
	}

	// A search with nothing to catch up on leaves the index file alone but
	// still records that it caught up.
	time.Sleep(10 * time.Millisecond)
	if code := run([]string{"search", "--index", indexFile, "katz"}, &out, &errOut); code != 0 {
		t.Fatalf("search exit %d: %s", code, errOut.String())
	}
	if after, _ := os.Stat(indexFile); !after.ModTime().Equal(built.ModTime()) {
		t.Errorf("search rewrote the index with nothing to catch up on")
	}
	idx, err := index.Load(indexFile)
	if err != nil {
		t.Fatal(err)
	}
	if !idx.CaughtUp(1).After(built.ModTime()) {
		t.Errorf("caught up %v, not after the index was built at %v", idx.CaughtUp(1), built.ModTime())
	}

	os.Rename(transcripts, transcripts+".away")
	if _, got := status(later); !strings.Contains(got, transcripts+"      1  ") || !strings.Contains(got, "\n  cannot be read now: no such file or directory; searches leave it out until it can\n") {
		t.Errorf("status with transcripts away = %q", got)
	}
	os.Rename(transcripts+".away", transcripts)

	data, _ := os.ReadFile(indexFile)
	os.WriteFile(indexFile, data[:len(data)-1], 0o644)
	if code, got := status(later); code != 1 || !strings.Contains(got, "\nThe index is damaged (unexpected EOF); the next search builds it again from "+notes+" and "+transcripts+".\n") {
		t.Errorf("status of damaged index: exit %d, output %q", code, got)
	}
}

func TestWhenAndByteSize(t *testing.T) {
	now := time.Date(2026, 12, 7, 14, 32, 0, 0, time.Local)
	for ago, want := range map[time.Duration]string{
		10 * time.Second:     "just now",
		time.Minute:          "1 minute ago",
		59 * time.Minute:     "59 minutes ago",
		time.Hour:            "1 hour ago",
		47 * time.Hour:       "47 hours ago",
		50 * time.Hour:       "2 days ago",
		400 * 24 * time.Hour: "400 days ago",
	} {
		then := now.Add(-ago)
		if got, want := when(then, now), then.Format("2006-01-02 15:04")+" ("+want+")"; got != want {
			t.Errorf("when(%v ago) = %q, want %q", ago, got, want)
		}
	}
	if got := when(time.Unix(0, 0), now); got != "never" {
		t.Errorf("when(zero) = %q", got)
	}
	for n, want := range map[int64]string{1: "1 byte", 999: "999 bytes", 1000: "1.0 kB", 12_345_678: "12.3 MB", 3_400_000_000: "3.4 GB"} {
		if got := byteSize(n); got != want {
			t.Errorf("byteSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSearchCorrectsWordsInNoNote(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"thaw.md":  "Permafrost thaw under the roads.",
		"names.md": "Schrödinger visited Besançon.",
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
	for _, c := range []struct {
		args       []string
		note, line string
		notice     string
	}{
		{[]string{"permafrsot"}, "thaw.md", "Permafrost thaw under the roads.", `No note has "permafrsot"; showing "permafrost" instead.` + "\n"},
		{[]string{"Schrodingr"}, "names.md", "Schrödinger visited Besançon.", `No note has "schrodingr"; showing "schrödinger" instead.` + "\n"},
		{[]string{"Besancn", "visited"}, "names.md", "Schrödinger visited Besançon.", `No note has "besancn"; showing "besancon" instead.` + "\n"},
		{[]string{"thaw", "roads"}, "thaw.md", "Permafrost thaw under the roads.", ""},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(append([]string{"search", "--index", indexFile}, c.args...), &out, &errOut); code != 0 {
			t.Fatalf("search %q exit %d: %s", c.args, code, errOut.String())
		}
		if got := out.String(); !strings.Contains(got, c.note+":1\n        "+c.line+"\n") {
			t.Errorf("search %q output = %q, want %s with its line", c.args, got, c.note)
		}
		if got := errOut.String(); got != c.notice {
			t.Errorf("search %q said %q, want %q", c.args, got, c.notice)
		}
	}

	errOut.Reset()
	if code := run([]string{"search", "--index", indexFile, "qwxzv"}, &out, &errOut); code != 1 || errOut.String() != "No matching notes.\n" {
		t.Errorf("search for a word with nothing close = exit %d, %q", code, errOut.String())
	}
}

func TestSearchExact(t *testing.T) {
	notes := t.TempDir()
	for name, body := range map[string]string{
		"spelled.md": "Mail from Mueller.",
		"umlaut.md":  "Mail from Müller.",
		"forms.md":   "Two glaciers.",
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

	if code, got, _ := search("Mueller"); code != 0 || !strings.Contains(got, "umlaut.md") || !strings.Contains(got, "spelled.md") {
		t.Errorf("Mueller = %d, %q; want both notes", code, got)
	}
	if code, got, _ := search("--exact", "Mueller"); code != 0 || strings.Contains(got, "umlaut.md") || !strings.Contains(got, "spelled.md:1\n        Mail from Mueller.\n") {
		t.Errorf("--exact Mueller = %d, %q; want only spelled.md", code, got)
	}
	if code, got, _ := search("glacier", "--exact"); code != 1 || got != "" {
		t.Errorf("--exact glacier = %d, %q; want nothing, though glaciers is there", code, got)
	}
	if code, got, said := search("--exact", "Muellr"); code != 1 || got != "" || said != "No matching notes.\n" {
		t.Errorf("--exact Muellr = %d, %q, %q; want no correction and no notes", code, got, said)
	}
	if code, _, said := search("Muellr"); code != 0 || !strings.Contains(said, `showing "mueller"`) {
		t.Errorf("Muellr = %d, %q; want a correction", code, said)
	}
}
