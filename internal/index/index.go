// Package index builds, stores and searches a full-text index of a notes folder.
package index

import (
	"bufio"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// formatVersion changes whenever the on-disk layout or the way notes are read
// changes, so an old index is rejected with a clear message instead of being
// misread or silently missing words. Version 2 decodes non-UTF-8 notes;
// version 3 records word positions for phrase search; version 4 indexes
// titles; version 5 records tags; version 6 records dates.
const formatVersion = 6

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
	Path        string   // relative to Index.Root, slash-separated
	Length      int      // number of tokens
	TitleLength int      // number of tokens in the title
	Tags        []string // from the front matter, normalized by normTag
	Date        string   // YYYY-MM-DD, as noteDate finds it
}

// Postings lists the documents one word occurs in, in ascending order, and
// where in each it occurs. Each field holds one value per document, so that
// loading an index allocates a few slices per word rather than per document.
type Postings struct {
	Docs   []int32
	Counts []int32 // occurrences in each document
	// Gaps holds the word's token offsets, document after document, as
	// uvarints, each the distance from the previous offset in the same
	// document (the first from 0). Ends[i] is where Docs[i]'s offsets end.
	Gaps []byte
	Ends []int32
}

// positions returns the ascending token offsets of the word in the i-th
// document of ps.
func (ps *Postings) positions(i int) []int32 {
	start := int32(0)
	if i > 0 {
		start = ps.Ends[i-1]
	}
	out := make([]int32, 0, ps.Counts[i])
	var pos uint64
	for buf := ps.Gaps[start:ps.Ends[i]]; len(buf) > 0; {
		gap, n := binary.Uvarint(buf)
		if n <= 0 {
			break
		}
		pos += gap
		out = append(out, int32(pos))
		buf = buf[n:]
	}
	return out
}

// find returns the index of doc in ps.Docs, or -1.
func (ps *Postings) find(doc int32) int {
	i := sort.Search(len(ps.Docs), func(i int) bool { return ps.Docs[i] >= doc })
	if i < len(ps.Docs) && ps.Docs[i] == doc {
		return i
	}
	return -1
}

// Index is an inverted index over the notes under Root.
type Index struct {
	Version int
	Root    string
	Docs    []Doc
	// Words maps each word to where it occurs. (Indexes before version 3
	// kept a differently shaped Postings field, which gob skips, so Load
	// still reaches the version check.)
	Words    map[string]*Postings
	TotalLen int64
	// TitleWords and TitleLen do the same for the notes' titles.
	TitleWords map[string]*Postings
	TitleLen   int64
}

// Result is one search hit.
type Result struct {
	Path    string // absolute path to the note
	Score   float64
	Matched int    // how many different query words and phrases the note contains
	Date    string // the note's date as YYYY-MM-DD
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
		Version:    formatVersion,
		Root:       absRoot,
		Words:      make(map[string]*Postings),
		TitleWords: make(map[string]*Postings),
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
		info, err := d.Info()
		if err != nil {
			skipped(Skip{Path: path, Reason: "cannot read", Files: 1, Err: err})
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return err
		}
		idx.add(filepath.ToSlash(rel), text, info.ModTime())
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

func (idx *Index) add(rel, text string, modified time.Time) {
	tokens := Tokenize(text)
	title := Tokenize(titleText(rel, text))
	id := int32(len(idx.Docs))
	idx.Docs = append(idx.Docs, Doc{Path: rel, Length: len(tokens), TitleLength: len(title), Tags: noteTags(text), Date: noteDate(rel, text, modified)})
	idx.TotalLen += int64(len(tokens))
	idx.TitleLen += int64(len(title))
	addPostings(idx.Words, id, tokens)
	addPostings(idx.TitleWords, id, title)
}

// addPostings records where each of the tokens of document id occurs.
func addPostings(words map[string]*Postings, id int32, tokens []string) {
	positions := make(map[string][]int)
	for i, t := range tokens {
		positions[t] = append(positions[t], i)
	}
	for t, pos := range positions {
		ps := words[t]
		if ps == nil {
			ps = &Postings{}
			words[t] = ps
		}
		ps.Docs = append(ps.Docs, id)
		ps.Counts = append(ps.Counts, int32(len(pos)))
		last := 0
		for _, p := range pos {
			ps.Gaps = binary.AppendUvarint(ps.Gaps, uint64(p-last))
			last = p
		}
		ps.Ends = append(ps.Ends, int32(len(ps.Gaps)))
	}
}

// Search ranks notes against query using BM25 and returns at most limit
// results, best first. Words in double quotes form a phrase, which matches
// only where its words stand next to each other, and a word ending in "*"
// matches every word that starts with it. Only notes containing every
// phrase and every word marked with "+", and none of the words or phrases
// marked with "-", are returned. A note that contains more of the different
// query words and phrases always ranks above one that contains fewer; BM25
// orders notes that contain the same number. A limit of zero or less returns
// all hits.
func (idx *Index) Search(query string, limit int) []Result {
	return idx.Find(query, Options{}, limit)
}

// SearchTitles is like Search but looks only at the notes' titles. A note's
// title is the title field of the front matter block at its top, or else its
// first Markdown heading, or else its file name without the extension.
func (idx *Index) SearchTitles(query string, limit int) []Result {
	return idx.Find(query, Options{Titles: true}, limit)
}

// Options narrow down a search.
type Options struct {
	// Titles limits matching to the notes' titles, as SearchTitles does.
	Titles bool
	// Tags limits the search to notes carrying every one of these tags in
	// their front matter, ignoring case and a leading "#". A tag also matches
	// the tags nested under it: "project" matches "project/ice".
	Tags []string
	// From and To, as YYYY-MM-DD, limit the search to notes dated between
	// them, both days included; DateRange makes them from partial dates. An
	// empty bound leaves that side open.
	From, To string
	// Folders limits the search to notes anywhere under a folder matching
	// one of these patterns, as made by FolderPattern: slash-separated paths
	// relative to the notes folder, ignoring case, where a part may use the
	// wildcards of path.Match and "**" stands for any number of folders.
	Folders []string
}

// Find is Search with options. When opt sets tags, dates or folders the query may be
// empty, or hold only words to leave out; Find then lists every note the
// options allow, minus those with a left-out word, oldest first and with a
// score of 0.
func (idx *Index) Find(query string, opt Options, limit int) []Result {
	words, totalLen, length := idx.Words, idx.TotalLen, func(d Doc) int { return d.Length }
	if opt.Titles {
		words, totalLen, length = idx.TitleWords, idx.TitleLen, func(d Doc) int { return d.TitleLength }
	}
	var tags []string
	for _, t := range opt.Tags {
		if t = normTag(t); t != "" {
			tags = append(tags, t)
		}
	}
	allowed := func(doc int32) bool {
		d := idx.Docs[doc].Date
		if opt.From != "" && d < opt.From || opt.To != "" && d > opt.To {
			return false
		}
		for _, t := range tags {
			if !hasTag(idx.Docs[doc].Tags, t) {
				return false
			}
		}
		if len(opt.Folders) == 0 {
			return true
		}
		for _, f := range opt.Folders {
			if inFolder(idx.Docs[doc].Path, f) {
				return true
			}
		}
		return false
	}
	filtered := len(tags) > 0 || opt.From != "" || opt.To != "" || len(opt.Folders) > 0
	return idx.search(query, limit, words, totalLen, length, allowed, filtered)
}

// HasTag reports whether any note carries tag, as Options.Tags matches it.
func (idx *Index) HasTag(tag string) bool {
	tag = normTag(tag)
	for _, d := range idx.Docs {
		if hasTag(d.Tags, tag) {
			return true
		}
	}
	return false
}

// search ranks the notes that allowed accepts against query using the
// postings in words, whose documents have the lengths given by length and add
// up to totalLen. If listAll is set and query looks for nothing, every
// allowed note without an excluded term is returned.
func (idx *Index) search(query string, limit int, words map[string]*Postings, totalLen int64, length func(Doc) int, allowed func(int32) bool, listAll bool) []Result {
	if len(idx.Docs) == 0 {
		return nil
	}
	n := float64(len(idx.Docs))
	avgLen := float64(totalLen) / n
	if avgLen == 0 {
		avgLen = 1
	}

	terms := parseQuery(query)
	required := 0
	scores := make(map[int32]float64)
	matched := make(map[int32]int)
	requiredMatched := make(map[int32]int)
	excluded := make(map[int32]bool)
	positive := 0
	for _, t := range terms {
		if t.excluded {
			for doc := range occurrences(words, t.words) {
				excluded[doc] = true
			}
			continue
		}
		positive++
		if t.required {
			required++
		}
		counts := occurrences(words, t.words)
		if len(counts) == 0 {
			if t.required {
				return nil
			}
			continue
		}
		df := float64(len(counts))
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		for doc, c := range counts {
			tf := float64(c)
			dl := float64(length(idx.Docs[doc]))
			scores[doc] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*dl/avgLen))
			matched[doc]++
			if t.required {
				requiredMatched[doc]++
			}
		}
	}

	if positive == 0 {
		if !listAll {
			return nil
		}
		for id := range idx.Docs {
			scores[int32(id)] = 0
		}
	}

	results := make([]Result, 0, len(scores))
	for id, s := range scores {
		if requiredMatched[id] < required || excluded[id] || !allowed(id) {
			continue
		}
		results = append(results, Result{
			Path:    filepath.Join(idx.Root, filepath.FromSlash(idx.Docs[id].Path)),
			Score:   s,
			Matched: matched[id],
			Date:    idx.Docs[id].Date,
		})
	}
	sort.Slice(results, func(i, j int) bool {
		if positive == 0 && results[i].Date != results[j].Date {
			return results[i].Date < results[j].Date
		}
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

// occurrences counts, for each document containing them, how many times
// words appear in a row according to postings. A word ending in "*" stands
// for every indexed word that starts with it.
func occurrences(postings map[string]*Postings, words []string) map[int32]int {
	lists := make([][]*Postings, len(words))
	for i, w := range words {
		if lists[i] = expand(postings, w); len(lists[i]) == 0 {
			return nil
		}
	}
	counts := make(map[int32]int)
	if len(words) == 1 {
		for _, ps := range lists[0] {
			for i, doc := range ps.Docs {
				counts[doc] += int(ps.Counts[i])
			}
		}
		return counts
	}
	seen := make(map[int32]bool)
	for _, ps := range lists[0] {
	docs:
		for _, doc := range ps.Docs {
			if seen[doc] {
				continue
			}
			seen[doc] = true
			next := make([][]int32, len(words)-1)
			for j, l := range lists[1:] {
				if next[j] = positionsIn(l, doc); len(next[j]) == 0 {
					continue docs
				}
			}
			c := 0
			for _, p := range positionsIn(lists[0], doc) {
				if followedBy(p, next) {
					c++
				}
			}
			if c > 0 {
				counts[doc] = c
			}
		}
	}
	return counts
}

// expand returns the postings of word, or of every word starting with it if
// it ends in "*".
func expand(postings map[string]*Postings, word string) []*Postings {
	prefix, ok := strings.CutSuffix(word, "*")
	if !ok {
		if ps := postings[word]; ps != nil {
			return []*Postings{ps}
		}
		return nil
	}
	var out []*Postings
	for w, ps := range postings {
		if strings.HasPrefix(w, prefix) {
			out = append(out, ps)
		}
	}
	return out
}

// positionsIn returns the ascending token offsets in doc of all the words
// whose postings are in lists.
func positionsIn(lists []*Postings, doc int32) []int32 {
	var out []int32
	for _, ps := range lists {
		if i := ps.find(doc); i >= 0 {
			out = append(out, ps.positions(i)...)
		}
	}
	if len(lists) > 1 {
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	}
	return out
}

// followedBy reports whether each of the ascending position lists in next
// holds the position that many places after p.
func followedBy(p int32, next [][]int32) bool {
	for i, ps := range next {
		want := p + int32(i) + 1
		j := sort.Search(len(ps), func(j int) bool { return ps[j] >= want })
		if j == len(ps) || ps[j] != want {
			return false
		}
	}
	return true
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

// Snippet finds the line of the file at path that contains the most quoted
// phrases and +words, then the most different query words and phrases
// overall, preferring the earliest such line, and returns its 1-based line
// number and text. Words and phrases marked with "-" are ignored. A phrase
// that runs onto the next line counts for the line where it starts. A line
// longer than width runes is cut to a window starting near the first match
// and stretching to take in as many later matches as fit, with "…" marking
// each side that was cut. It returns 0 and "" if the file cannot be read or
// no line matches.
func Snippet(path, query string, width int) (int, string) {
	text, err := readNote(path)
	if err != nil {
		return 0, ""
	}
	var terms []term
	for _, t := range parseQuery(query) {
		if !t.excluded {
			terms = append(terms, t)
		}
	}
	if len(terms) == 0 {
		return 0, ""
	}

	type token struct {
		line int // index into lines
		span [2]int
		word string
	}
	var (
		lines  [][]rune
		tokens []token
	)
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), len(text)+1)
	for sc.Scan() {
		line := []rune(strings.TrimSpace(sc.Text()))
		for _, span := range tokenSpans(line) {
			tokens = append(tokens, token{len(lines), span, strings.ToLower(string(line[span[0]:span[1]]))})
		}
		lines = append(lines, line)
	}

	found := make([]map[int]bool, len(lines)) // terms matched on each line
	matches := make([][][2]int, len(lines))
	for ti, t := range terms {
		for i := 0; i+len(t.words) <= len(tokens); i++ {
			ok := true
			for j, w := range t.words {
				if !matchWord(tokens[i+j].word, w) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			l := tokens[i].line
			span := tokens[i].span
			for j := 1; j < len(t.words) && tokens[i+j].line == l; j++ {
				span[1] = tokens[i+j].span[1]
			}
			if found[l] == nil {
				found[l] = make(map[int]bool)
			}
			found[l][ti] = true
			matches[l] = append(matches[l], span)
		}
	}

	// Required terms decide which notes match at all, so a line holding more
	// of them wins before the count of all terms is compared.
	requiredOn := func(l int) int {
		n := 0
		for ti := range found[l] {
			if terms[ti].required {
				n++
			}
		}
		return n
	}
	best := -1
	for l := range lines {
		if len(found[l]) == 0 {
			continue
		}
		if best < 0 || requiredOn(l) > requiredOn(best) ||
			requiredOn(l) == requiredOn(best) && len(found[l]) > len(found[best]) {
			best = l
		}
	}
	if best < 0 {
		return 0, ""
	}

	ms := matches[best]
	sort.Slice(ms, func(i, j int) bool { return ms[i][0] < ms[j][0] })
	start, end := ms[0][0], ms[0][1]
	for _, m := range ms[1:] {
		if m[1]-start > width-2 {
			break
		}
		end = max(end, m[1])
	}
	return best + 1, excerpt(lines[best], start, end, width)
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
