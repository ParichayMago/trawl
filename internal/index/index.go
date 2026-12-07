// Package index builds, stores and searches a full-text index of a notes folder.
package index

import (
	"bufio"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// formatVersion changes whenever the on-disk layout or the way notes are read
// changes, so an old index is rejected with a clear message instead of being
// misread or silently missing words. Version 2 decodes non-UTF-8 notes.
const formatVersion = 2

// BM25 parameters; these are the commonly used defaults.
const (
	k1 = 1.2
	b  = 0.75
)

var noteExtensions = map[string]bool{
	".md":       true,
	".markdown": true,
	".txt":      true,
	".text":     true,
}

// Doc is one indexed note.
type Doc struct {
	Path   string // relative to Index.Root, slash-separated
	Length int    // number of tokens
}

// Posting records how often a term occurs in one document.
type Posting struct {
	Doc   int32
	Count int32
}

// Index is an inverted index over the notes under Root.
type Index struct {
	Version  int
	Root     string
	Docs     []Doc
	Postings map[string][]Posting
	TotalLen int64
}

// Result is one search hit.
type Result struct {
	Path    string // absolute path to the note
	Score   float64
	Matched int // how many different query words the note contains
}

// IsNote reports whether a file name looks like a note trawl should index.
func IsNote(name string) bool {
	return noteExtensions[strings.ToLower(filepath.Ext(name))]
}

// Tokenize lowercases text and splits it into runs of letters and digits.
func Tokenize(text string) []string {
	var tokens []string
	for _, f := range strings.FieldsFunc(text, isSeparator) {
		tokens = append(tokens, strings.ToLower(f))
	}
	return tokens
}

func isSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// Skip describes something under the notes folder that Build left out.
type Skip struct {
	Path   string // absolute path
	Dir    bool   // whether Path is a folder
	Reason string
	// Files is how many files the skip accounts for: 1 for a single file, the
	// number of regular files inside for a hidden folder, and 0 for a folder
	// that could not be read.
	Files int
	Err   error // set when the skip is due to a read error
}

// Build walks root and indexes every note file beneath it. Hidden files and
// folders (such as .git or .obsidian), files that aren't notes, symbolic
// links and unreadable files are left out, and each is reported to skipped
// if it is non-nil.
func Build(root string, skipped func(Skip)) (*Index, error) {
	if skipped == nil {
		skipped = func(Skip) {}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", absRoot)
	}

	idx := &Index{
		Version:  formatVersion,
		Root:     absRoot,
		Postings: make(map[string][]Posting),
	}
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == absRoot {
				return err
			}
			if d != nil && d.IsDir() {
				skipped(Skip{Path: path, Dir: true, Reason: "cannot read folder", Err: err})
				return fs.SkipDir
			}
			skipped(Skip{Path: path, Reason: "cannot read", Files: 1, Err: err})
			return nil
		}
		if path == absRoot {
			return nil
		}
		hidden := strings.HasPrefix(d.Name(), ".")
		switch {
		case d.IsDir() && hidden:
			n := countFiles(path)
			skipped(Skip{Path: path, Dir: true, Reason: fmt.Sprintf("hidden folder, %d %s inside", n, plural(n, "file", "files")), Files: n})
			return fs.SkipDir
		case d.IsDir():
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			skipped(Skip{Path: path, Reason: "symbolic link, not followed", Files: 1})
			return nil
		case !d.Type().IsRegular():
			skipped(Skip{Path: path, Reason: "not a regular file", Files: 1})
			return nil
		case hidden:
			skipped(Skip{Path: path, Reason: "hidden file", Files: 1})
			return nil
		case !IsNote(d.Name()):
			reason := "no file extension"
			if ext := filepath.Ext(d.Name()); ext != "" {
				reason = "not a note type (" + ext + ")"
			}
			skipped(Skip{Path: path, Reason: reason, Files: 1})
			return nil
		}
		text, err := readNote(path)
		if err != nil {
			skipped(Skip{Path: path, Reason: "cannot read", Files: 1, Err: err})
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return err
		}
		idx.add(filepath.ToSlash(rel), text)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return idx, nil
}

// countFiles counts the regular files anywhere under dir, the way
// "find dir -type f" would, ignoring anything it cannot read.
func countFiles(dir string) int {
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			n++
		}
		return nil
	})
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (idx *Index) add(rel, text string) {
	tokens := Tokenize(text)
	id := int32(len(idx.Docs))
	idx.Docs = append(idx.Docs, Doc{Path: rel, Length: len(tokens)})
	idx.TotalLen += int64(len(tokens))

	counts := make(map[string]int32)
	for _, t := range tokens {
		counts[t]++
	}
	for t, c := range counts {
		idx.Postings[t] = append(idx.Postings[t], Posting{Doc: id, Count: c})
	}
}

// Search ranks notes against the words in query using BM25 and returns at
// most limit results, best first. A note that contains more of the different
// query words always ranks above one that contains fewer; BM25 orders notes
// that contain the same number. A limit of zero or less returns all hits.
func (idx *Index) Search(query string, limit int) []Result {
	if len(idx.Docs) == 0 {
		return nil
	}
	n := float64(len(idx.Docs))
	avgLen := float64(idx.TotalLen) / n
	if avgLen == 0 {
		avgLen = 1
	}

	scores := make(map[int32]float64)
	matched := make(map[int32]int)
	seen := make(map[string]bool)
	for _, term := range Tokenize(query) {
		if seen[term] {
			continue
		}
		seen[term] = true
		postings := idx.Postings[term]
		if len(postings) == 0 {
			continue
		}
		df := float64(len(postings))
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		for _, p := range postings {
			tf := float64(p.Count)
			dl := float64(idx.Docs[p.Doc].Length)
			scores[p.Doc] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*dl/avgLen))
			matched[p.Doc]++
		}
	}

	results := make([]Result, 0, len(scores))
	for id, s := range scores {
		results = append(results, Result{
			Path:    filepath.Join(idx.Root, filepath.FromSlash(idx.Docs[id].Path)),
			Score:   s,
			Matched: matched[id],
		})
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Matched != results[j].Matched {
			return results[i].Matched > results[j].Matched
		}
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].Path < results[j].Path
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results
}

// Save writes the index to path, creating parent directories as needed. The
// file is replaced atomically so a failed run never leaves a broken index.
func (idx *Index) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".trawl-index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriter(tmp)
	if err := gob.NewEncoder(w).Encode(idx); err != nil {
		tmp.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ErrNoIndex is returned by Load when no index file exists yet.
var ErrNoIndex = errors.New("no index found")

// Load reads an index previously written by Save.
func Load(path string) (*Index, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoIndex
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var idx Index
	if err := gob.NewDecoder(bufio.NewReader(f)).Decode(&idx); err != nil {
		return nil, fmt.Errorf("reading index %s: %w", path, err)
	}
	if idx.Version != formatVersion {
		return nil, fmt.Errorf("index %s was written by a different version of trawl; run trawl index again", path)
	}
	return &idx, nil
}

// Snippet finds the line of the file at path that contains the most
// different query words, preferring the earliest such line, and returns its
// 1-based line number and text. A line longer than width runes is cut to a
// window starting near the first matching word and stretching to take in as
// many later matches as fit, with "…" marking each side that was cut. It
// returns 0 and "" if the file cannot be read or no line matches.
func Snippet(path, query string, width int) (int, string) {
	text, err := readNote(path)
	if err != nil {
		return 0, ""
	}
	want := make(map[string]bool)
	for _, t := range Tokenize(query) {
		want[t] = true
	}
	if len(want) == 0 {
		return 0, ""
	}

	var (
		bestLine    int
		bestCount   int
		bestText    []rune
		bestMatches [][2]int
	)
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), len(text)+1)
	for n := 1; sc.Scan(); n++ {
		line := []rune(strings.TrimSpace(sc.Text()))
		found := make(map[string]bool)
		var matches [][2]int
		for _, span := range tokenSpans(line) {
			if w := strings.ToLower(string(line[span[0]:span[1]])); want[w] {
				found[w] = true
				matches = append(matches, span)
			}
		}
		if len(found) > bestCount {
			bestLine, bestCount, bestText, bestMatches = n, len(found), line, matches
			if bestCount == len(want) {
				break
			}
		}
	}
	if bestLine == 0 {
		return 0, ""
	}

	start, end := bestMatches[0][0], bestMatches[0][1]
	for _, m := range bestMatches[1:] {
		if m[1]-start > width-2 {
			break
		}
		end = m[1]
	}
	return bestLine, excerpt(bestText, start, end, width)
}

// tokenSpans returns the [start, end) rune offsets of the tokens in line,
// split the same way as Tokenize.
func tokenSpans(line []rune) [][2]int {
	var spans [][2]int
	start := -1
	for i, r := range line {
		if isSeparator(r) {
			if start >= 0 {
				spans = append(spans, [2]int{start, i})
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		spans = append(spans, [2]int{start, len(line)})
	}
	return spans
}

// excerpt returns at most width runes of line centred on line[start:end],
// moving cut edges to word boundaries where that doesn't lose the match.
func excerpt(line []rune, start, end, width int) string {
	if width <= 0 || len(line) <= width {
		return string(line)
	}
	// Leave room for an ellipsis on each side.
	w := width - 2
	if w < 1 {
		w = 1
	}
	begin := start - (w-(end-start))/2
	if begin > start {
		begin = start
	}
	begin = max(0, min(begin, len(line)-w))
	stop := begin + w
	// Give the unused ellipsis slot to the text when one side isn't cut.
	if begin == 0 {
		stop++
	} else if stop == len(line) {
		begin--
	}

	if begin > 0 && !isSeparator(line[begin-1]) {
		for b := begin; b < start; b++ {
			if isSeparator(line[b]) {
				begin = b
				break
			}
		}
	}
	if stop < len(line) && !isSeparator(line[stop]) {
		for s := stop; s > end; s-- {
			if isSeparator(line[s-1]) {
				stop = s
				break
			}
		}
	}

	out := strings.TrimSpace(string(line[begin:stop]))
	if begin > 0 {
		out = "…" + out
	}
	if stop < len(line) {
		out += "…"
	}
	return out
}
