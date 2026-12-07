// Package index builds, stores and searches a full-text index of a notes folder.
package index

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// formatVersion changes whenever the on-disk layout or the way notes are read
// changes, so an old index is recognised, and built again, instead of being
// misread or silently missing words. Version 2 decodes non-UTF-8 notes;
// version 3 records word positions for phrase search; version 4 indexes
// titles; version 5 records tags; version 6 records dates; version 7 records
// each note's size and modification time for Update; version 8 dates notes
// by their year folders; version 9 keeps the modification day when it falls
// within the year folder's year; version 10 indexes several folders; version
// 11 puts a header with the folders and a checksum before the index; version
// 12 folds accents and keeps combining marks inside words; version 13 keeps
// umlauts; version 14 reads raised and lowered digits as digits.
const formatVersion = 14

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
	Root        int      // which of Index.Roots the note is in
	Path        string   // relative to that folder, slash-separated
	Length      int      // number of tokens
	TitleLength int      // number of tokens in the title
	Tags        []string // from the front matter, normalized by normTag
	Date        string   // YYYY-MM-DD, or YYYY or YYYY-MM, as noteDate finds it
	// Size and Modified (in Unix nanoseconds) are the file's when it was
	// read, so Update can tell whether it has changed since.
	Size     int64
	Modified int64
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

// Index is an inverted index over the notes under Roots.
type Index struct {
	Version int
	// Roots are the folders indexed, as absolute paths. None lies inside
	// another.
	Roots []string
	Docs  []Doc
	// Words maps each word to where it occurs. (Indexes before version 3
	// kept a differently shaped Postings field, which gob skips, so Load
	// still reaches the version check.)
	Words    map[string]*Postings
	TotalLen int64
	// TitleWords and TitleLen do the same for the notes' titles.
	TitleWords map[string]*Postings
	TitleLen   int64
	// Scanned holds when, in Unix nanoseconds, each of Roots was last walked
	// by Build or Update.
	Scanned []int64

	// offline marks the Roots that the last Update could not read. Their
	// notes stay in the index but are left out of searches.
	offline map[int]bool
}

// Result is one search hit.
type Result struct {
	Path    string // absolute path to the note
	Score   float64
	Matched int // how many different query words and phrases the note contains
	// Exact is how many of those it contains as typed, rather than only in
	// another form, such as glaciers for glacier.
	Exact int
	Date  string // the note's date as YYYY-MM-DD, or YYYY or YYYY-MM if that is all that is known
	// Modified is when the note was last changed, as of the last Build or
	// Update.
	Modified time.Time
}

// IsNote reports whether a file name looks like a note trawl should index.
func IsNote(name string) bool {
	return noteExtensions[strings.ToLower(filepath.Ext(name))]
}

// Tokenize splits text into words, runs of letters and digits along with the
// accents and other marks written on them, and folds each one (see fold).
// Raised and lowered digits, as in CO₂ and δ¹⁸O, count as digits.
func Tokenize(text string) []string {
	tokens, _ := tokenize(text)
	return tokens
}

// tokenize is Tokenize, also returning for each token the word it is
// indexed as besides, or "": for a word ending in raised digits, which may
// be a footnote mark as in "retreat¹", the word without them.
func tokenize(text string) (tokens, also []string) {
	rs := []rune(text)
	for _, span := range tokenSpans(rs) {
		word := rs[span[0]:span[1]]
		a := ""
		if bare := withoutFootnoteMark(word); bare != nil {
			a = fold(string(bare))
		}
		tokens = append(tokens, fold(string(word)))
		also = append(also, a)
	}
	return tokens, also
}

// withoutFootnoteMark returns word without the raised digits it ends in, or
// nil if it doesn't end in any or is nothing but them.
func withoutFootnoteMark(word []rune) []rune {
	end := len(word)
	for end > 0 && isSuperscriptDigit(word[end-1]) {
		end--
	}
	if end == len(word) || end == 0 {
		return nil
	}
	return word[:end]
}

func isSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !isSuperscriptDigit(r) && !isSubscriptDigit(r)
}

// isSuperscriptDigit reports whether r is one of ⁰¹²³⁴⁵⁶⁷⁸⁹, which fold
// turns into ordinary digits.
func isSuperscriptDigit(r rune) bool {
	return r == '¹' || r == '²' || r == '³' || r == '⁰' || r >= '⁴' && r <= '⁹'
}

// isSubscriptDigit reports whether r is one of ₀₁₂₃₄₅₆₇₈₉.
func isSubscriptDigit(r rune) bool {
	return r >= '₀' && r <= '₉'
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

// Build walks the folders in roots and indexes every note file beneath
// them. Hidden files and folders (such as .git or .obsidian), files that
// aren't notes, symbolic links and unreadable files are left out, and each
// is reported to skipped if it is non-nil. No folder may lie inside another.
func Build(roots []string, skipped func(Skip)) (*Index, error) {
	if skipped == nil {
		skipped = func(Skip) {}
	}
	if len(roots) == 0 {
		return nil, errors.New("no folder to index")
	}
	idx := &Index{
		Version:    formatVersion,
		Words:      make(map[string]*Postings),
		TitleWords: make(map[string]*Postings),
	}
	for _, root := range roots {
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
		for _, other := range idx.Roots {
			switch {
			case other == absRoot:
				return nil, fmt.Errorf("%s is given twice", absRoot)
			case within(other, absRoot):
				return nil, fmt.Errorf("%s is inside %s; index only %s", absRoot, other, other)
			case within(absRoot, other):
				return nil, fmt.Errorf("%s is inside %s; index only %s", other, absRoot, absRoot)
			}
		}
		idx.Roots = append(idx.Roots, absRoot)
	}
	for ri, root := range idx.Roots {
		idx.Scanned = append(idx.Scanned, time.Now().UnixNano())
		err := walk(root, skipped, false, func(path, rel string, info fs.FileInfo) {
			text, err := readNote(path)
			if err != nil {
				skipped(Skip{Path: path, Reason: "cannot read", Files: 1, Err: err})
				return
			}
			idx.add(ri, rel, text, info)
		})
		if err != nil {
			return nil, err
		}
	}
	return idx, nil
}

// within reports whether path lies inside the folder dir; both are clean
// absolute paths.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Path returns the absolute path of the note doc.
func (idx *Index) Path(doc Doc) string {
	return filepath.Join(idx.Roots[doc.Root], filepath.FromSlash(doc.Path))
}

// walk calls note for every note file under absRoot with its path, its
// slash-separated path relative to absRoot and its file information, and
// reports to skipped everything else, as Build describes. If onlyErrors is
// set, only what could not be read is reported, which saves counting the
// files inside hidden folders.
func walk(absRoot string, skipped func(Skip), onlyErrors bool, note func(path, rel string, info fs.FileInfo)) error {
	return filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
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
		report := func(s Skip) {
			if !onlyErrors {
				skipped(s)
			}
		}
		switch {
		case d.IsDir() && hidden:
			if !onlyErrors {
				n := countFiles(path)
				skipped(Skip{Path: path, Dir: true, Reason: fmt.Sprintf("hidden folder, %d %s inside", n, plural(n, "file", "files")), Files: n})
			}
			return fs.SkipDir
		case d.IsDir():
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			report(Skip{Path: path, Reason: "symbolic link, not followed", Files: 1})
			return nil
		case !d.Type().IsRegular():
			report(Skip{Path: path, Reason: "not a regular file", Files: 1})
			return nil
		case hidden:
			report(Skip{Path: path, Reason: "hidden file", Files: 1})
			return nil
		case !IsNote(d.Name()):
			reason := "no file extension"
			if ext := filepath.Ext(d.Name()); ext != "" {
				reason = "not a note type (" + ext + ")"
			}
			report(Skip{Path: path, Reason: reason, Files: 1})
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
		note(path, filepath.ToSlash(rel), info)
		return nil
	})
}

// Changes counts the notes Update found added, changed and removed.
type Changes struct {
	Added, Changed, Removed int
	// Offline holds an error for each indexed folder Update could not read.
	// Its notes are kept, unchanged, but left out of searches.
	Offline []error
}

// Any reports whether Update changed the index at all.
func (c Changes) Any() bool {
	return c.Added+c.Changed+c.Removed > 0
}

// racyWindow is how close to the start of a scan a note may have been
// modified for its modification time not to prove that it is unchanged:
// a later edit within the file system's timestamp granularity (up to two
// seconds on FAT) can leave the time and, by chance, the size as they were.
const racyWindow = 2 * time.Second

// Update brings the index in line with the indexed folders, so that it
// holds what Build would now find there. It reads again only the notes that
// were added since the index was built or last updated, or whose size or
// modification time has changed, and drops the notes that were deleted or
// can no longer be read. Notes it cannot read are reported to skipped if it
// is non-nil; nothing else is.
//
// A folder that cannot be read at all, such as one on a drive that isn't
// mounted, is reported in Changes.Offline; its notes are kept as they were
// but left out of searches until an Update can read it again. If no folder
// can be read, Update fails and leaves the index unchanged.
func (idx *Index) Update(skipped func(Skip)) (Changes, error) {
	if skipped == nil {
		skipped = func(Skip) {}
	}
	type key struct {
		root int
		path string
	}
	var ch Changes
	old := len(idx.Docs)
	byPath := make(map[key]int, old)
	for i, d := range idx.Docs {
		byPath[key{d.Root, d.Path}] = i
	}
	keep := make([]bool, old)
	offline := make(map[int]bool)
	scannedAt := slices.Clone(idx.Scanned)
	for ri, root := range idx.Roots {
		scanned := time.Now().UnixNano()
		racy := idx.Scanned[ri] - int64(racyWindow)
		err := checkFolder(root)
		if err == nil {
			err = walk(root, skipped, true, func(path, rel string, info fs.FileInfo) {
				id, known := byPath[key{ri, rel}]
				if known {
					d := idx.Docs[id]
					modified := info.ModTime().UnixNano()
					if d.Size == info.Size() && d.Modified == modified && modified < racy {
						keep[id] = true
						return
					}
				}
				text, err := readNote(path)
				if err != nil {
					skipped(Skip{Path: path, Reason: "cannot read", Files: 1, Err: err})
					return
				}
				if known {
					ch.Changed++
				} else {
					ch.Added++
				}
				idx.add(ri, rel, text, info)
			})
		}
		if err != nil {
			// walk fails only when it cannot read the folder itself, before
			// any of its notes has been added.
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			offline[ri] = true
			ch.Offline = append(ch.Offline, fmt.Errorf("cannot read the notes folder %s: %w", root, err))
			continue
		}
		scannedAt[ri] = scanned
	}
	if len(offline) == len(idx.Roots) {
		return Changes{}, ch.Offline[0]
	}
	for id, d := range idx.Docs[:old] {
		if offline[d.Root] {
			keep[id] = true
		}
	}
	// Notes read again were added anew, so their old entries go along with
	// those of the notes that are gone.
	drop := make([]bool, len(idx.Docs))
	dropped := 0
	for id, k := range keep {
		if !k {
			drop[id] = true
			dropped++
		}
	}
	ch.Removed = dropped - ch.Changed
	idx.remove(drop, dropped)
	idx.offline = offline
	idx.Scanned = scannedAt
	return ch, nil
}

// checkFolder returns an error unless dir is a folder that exists.
func checkFolder(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("not a directory")
	}
	return nil
}

// online reports whether the note doc is in a folder the last Update could
// read.
func (idx *Index) online(doc Doc) bool {
	return !idx.offline[doc.Root]
}

// remove deletes the n documents marked in drop, renumbering the rest in
// their existing order.
func (idx *Index) remove(drop []bool, n int) {
	if n == 0 {
		return
	}
	ids := make([]int32, len(idx.Docs))
	docs := idx.Docs[:0]
	for i, d := range idx.Docs {
		if drop[i] {
			ids[i] = -1
			idx.TotalLen -= int64(d.Length)
			idx.TitleLen -= int64(d.TitleLength)
			continue
		}
		ids[i] = int32(len(docs))
		docs = append(docs, d)
	}
	clear(idx.Docs[len(docs):])
	idx.Docs = docs
	renumber(idx.Words, ids)
	renumber(idx.TitleWords, ids)
}

// renumber gives each document in words the new number ids holds for it,
// leaving out those whose new number is -1 and words left with no documents.
func renumber(words map[string]*Postings, ids []int32) {
	for w, ps := range words {
		k, start, end := 0, int32(0), int32(0)
		for i, doc := range ps.Docs {
			next := ps.Ends[i]
			if id := ids[doc]; id >= 0 {
				ps.Docs[k] = id
				ps.Counts[k] = ps.Counts[i]
				end += int32(copy(ps.Gaps[end:], ps.Gaps[start:next]))
				ps.Ends[k] = end
				k++
			}
			start = next
		}
		if k == 0 {
			delete(words, w)
			continue
		}
		ps.Docs, ps.Counts, ps.Ends, ps.Gaps = ps.Docs[:k], ps.Counts[:k], ps.Ends[:k], ps.Gaps[:end]
	}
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

func (idx *Index) add(root int, rel, text string, info fs.FileInfo) {
	tokens, also := tokenize(text)
	title, titleAlso := tokenize(titleText(rel, text))
	id := int32(len(idx.Docs))
	idx.Docs = append(idx.Docs, Doc{
		Root:        root,
		Path:        rel,
		Length:      len(tokens),
		TitleLength: len(title),
		Tags:        noteTags(text),
		Date:        noteDate(rel, text, info.ModTime()),
		Size:        info.Size(),
		Modified:    info.ModTime().UnixNano(),
	})
	idx.TotalLen += int64(len(tokens))
	idx.TitleLen += int64(len(title))
	addPostings(idx.Words, id, tokens, also)
	addPostings(idx.TitleWords, id, title, titleAlso)
}

// addPostings records where each of the tokens of document id occurs, and
// where each word in also, if it is not nil, occurs as well: also[i], unless
// it is "", is indexed at the position of tokens[i] too.
func addPostings(words map[string]*Postings, id int32, tokens, also []string) {
	positions := make(map[string][]int)
	for i, t := range tokens {
		positions[t] = append(positions[t], i)
		if also != nil && also[i] != "" {
			positions[also[i]] = append(positions[also[i]], i)
		}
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
// results, best first. A word matches its other forms too (see stem), and
// one ending in "*" every word that starts with it. Words in double quotes
// form a phrase, which matches only where its words stand next to each
// other. Only notes containing every phrase and every word marked with "+",
// and none of the words or phrases marked with "-", are returned. A note that
// contains more of the different query words and phrases always ranks above
// one that contains fewer, and then one containing more of them as typed
// above one containing fewer; BM25 orders notes alike in both. A limit of
// zero or less returns all hits.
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
	// empty bound leaves that side open. A note known only to be from a
	// year or month is included only if all of it lies between them.
	From, To string
	// Folders limits the search to notes anywhere under one of these
	// folders, as made by FolderPattern: slash-separated paths relative to an
	// indexed folder, ignoring case, where a part may use the wildcards of
	// path.Match and "**" stands for any number of folders.
	Folders []Folder
	// Since, if not zero, limits the search to notes last changed at or after
	// it, as ChangedSince makes it, and puts the most recently changed notes
	// first: a note containing more of the different query words and phrases
	// still ranks above one containing fewer, and then one containing more of
	// them as typed, but after that the time they were changed, not BM25,
	// decides.
	Since time.Time
	// Literal matches each query word only as written, ignoring case alone:
	// not with other accents or umlaut spellings, not in other forms, and
	// raised or lowered digits only as such. Words in a note that end in
	// raised digits are still also matched without them, as these are
	// usually footnote marks.
	Literal bool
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
		if !idx.online(idx.Docs[doc]) {
			return false
		}
		first, last := dateBounds(idx.Docs[doc].Date)
		if opt.From != "" && first < opt.From || opt.To != "" && last > opt.To {
			return false
		}
		if !opt.Since.IsZero() && idx.Docs[doc].Modified < opt.Since.UnixNano() {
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
			if f.has(idx.Docs[doc]) {
				return true
			}
		}
		return false
	}
	if opt.Literal {
		words = idx.literalWords(query, opt.Titles)
	}
	filtered := len(tags) > 0 || opt.From != "" || opt.To != "" || len(opt.Folders) > 0 || !opt.Since.IsZero()
	return idx.search(query, limit, words, totalLen, length, allowed, filtered, !opt.Since.IsZero(), opt.Literal)
}

// HasTag reports whether any note carries tag, as Options.Tags matches it.
func (idx *Index) HasTag(tag string) bool {
	tag = normTag(tag)
	for _, d := range idx.Docs {
		if idx.online(d) && hasTag(d.Tags, tag) {
			return true
		}
	}
	return false
}

// search ranks the notes that allowed accepts against query using the
// postings in words, whose documents have the lengths given by length and add
// up to totalLen. If newest is set, the most recently changed notes come
// first among those matching the same number of query terms, and of them as
// typed; otherwise BM25
// orders them, or, when query looks for nothing, the notes' dates, oldest
// first. If listAll is set and query looks for nothing, every
// allowed note without an excluded term is returned. If lit is set, words
// holds literal keys (see literalWords) and each query word matches only
// itself.
func (idx *Index) search(query string, limit int, words map[string]*Postings, totalLen int64, length func(Doc) int, allowed func(int32) bool, listAll, newest, lit bool) []Result {
	if len(idx.Docs) == 0 {
		return nil
	}
	n := float64(len(idx.Docs))
	avgLen := float64(totalLen) / n
	if avgLen == 0 {
		avgLen = 1
	}

	terms := parseQuery(query)
	how, typed := loose, asTyped
	if lit {
		terms = parseQueryWith(query, literalKey)
		how, typed = literal, literal
	}
	required := 0
	scores := make(map[int32]float64)
	matched := make(map[int32]int)
	exact := make(map[int32]int)
	requiredMatched := make(map[int32]int)
	excluded := make(map[int32]bool)
	positive := 0
	for _, t := range terms {
		if t.excluded {
			for doc := range occurrences(words, t.words, how) {
				excluded[doc] = true
			}
			continue
		}
		positive++
		if t.required {
			required++
		}
		counts := occurrences(words, t.words, how)
		if len(counts) == 0 {
			if t.required {
				return nil
			}
			continue
		}
		for doc := range occurrences(words, t.words, typed) {
			exact[doc]++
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
			Path:     idx.Path(idx.Docs[id]),
			Score:    s,
			Matched:  matched[id],
			Exact:    exact[id],
			Date:     idx.Docs[id].Date,
			Modified: time.Unix(0, idx.Docs[id].Modified),
		})
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.Matched != b.Matched {
			return a.Matched > b.Matched
		}
		if a.Exact != b.Exact {
			return a.Exact > b.Exact
		}
		switch {
		case newest && !a.Modified.Equal(b.Modified):
			return a.Modified.After(b.Modified)
		case !newest && positive == 0 && a.Date != b.Date:
			return a.Date < b.Date
		case a.Score != b.Score:
			return a.Score > b.Score
		}
		return a.Path < b.Path
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results
}

// matching says which other words a query word stands for.
type matching int

const (
	loose   matching = iota // its spellings and their other forms
	asTyped                 // its spellings
	literal                 // only itself
)

// occurrences counts, for each document containing them, how many times
// words appear in a row according to postings, each word standing for what
// expand makes of it.
func occurrences(postings map[string]*Postings, words []string, how matching) map[int32]int {
	lists := make([][]*Postings, len(words))
	for i, w := range words {
		if lists[i] = expand(postings, w, how); len(lists[i]) == 0 {
			return nil
		}
	}
	counts := make(map[int32]int)
	if len(words) == 1 {
		// A word ending in raised digits is indexed twice at the same spot
		// (see tokenize), and a prefix may match both, so a note in several
		// of the lists counts each spot once.
		in := make(map[int32]int)
		for _, ps := range lists[0] {
			for i, doc := range ps.Docs {
				counts[doc] += int(ps.Counts[i])
				in[doc]++
			}
		}
		for doc, n := range in {
			if n > 1 {
				counts[doc] = len(positionsIn(lists[0], doc))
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

// expand returns the postings of each spelling of word (see spellings and
// withUmlautsFound) and, when how is loose, of the indexed words with the
// same stem as one of them; or, if word ends in "*", of every word starting
// with a spelling of what comes before. When how is literal, word has no
// other spellings.
func expand(postings map[string]*Postings, word string, how matching) []*Postings {
	prefix, isPrefix := strings.CutSuffix(word, "*")
	if isPrefix {
		keys := []string{prefix}
		if how != literal {
			keys = spellings(prefix)
		}
		var out []*Postings
		for w, ps := range postings {
			for _, k := range keys {
				if strings.HasPrefix(w, k) {
					out = append(out, ps)
					break
				}
			}
		}
		return out
	}
	if how == literal {
		if ps := postings[word]; ps != nil {
			return []*Postings{ps}
		}
		return nil
	}
	keys := withUmlautsFound(spellings(word), func(w string) bool { return postings[w] != nil })
	var out []*Postings
	seen := make(map[string]bool)
	for _, k := range keys {
		if ps := postings[k]; ps != nil {
			out = append(out, ps)
			seen[k] = true
		}
	}
	if how == asTyped {
		return out
	}
	// Every form of a word starts with its stem but for the last letter
	// (study and studies with studi), except for a few exceptions.
	var stems []string
	for _, k := range keys {
		if hasForms(k) {
			stems = append(stems, stem(k))
		}
	}
	if len(stems) == 0 {
		return out
	}
	for w, ps := range postings {
		if seen[w] {
			continue
		}
		for _, s := range stems {
			if (strings.HasPrefix(w, s[:len(s)-1]) || w[0] == s[0] && stemExceptions[w] != "") && stem(w) == s {
				out = append(out, ps)
				break
			}
		}
	}
	return out
}

// positionsIn returns the ascending token offsets in doc of all the words
// whose postings are in lists, each offset once.
func positionsIn(lists []*Postings, doc int32) []int32 {
	var out []int32
	for _, ps := range lists {
		if i := ps.find(doc); i >= 0 {
			out = append(out, ps.positions(i)...)
		}
	}
	if len(lists) > 1 {
		slices.Sort(out)
		out = slices.Compact(out)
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

// Snippet finds the line of the file at path that contains the most quoted
// phrases and +words, then the most different query words and phrases
// overall, preferring the earliest such line, and returns its 1-based line
// number and text. Words and phrases marked with "-" are ignored. A phrase
// that runs onto the next line counts for the line where it starts. A line
// longer than width runes is cut to a window starting near the first match
// and stretching to take in as many later matches as fit, with "…" marking
// each side that was cut. It returns 0 and "" if the file cannot be read or
// no line matches.
//
// Snippet matches words as a search does, except that it cannot tell which
// umlauts the notes hold, and so misses the spellings that follow from them
// (see withUmlautsFound); the Snippet method of an Index doesn't.
func Snippet(path, query string, width int) (int, string) {
	return snippet(path, query, width, nil, false)
}

// Snippet is like the Snippet function, but matches words exactly as a
// search of idx does, with Options.Literal set to literal.
func (idx *Index) Snippet(path, query string, width int, literal bool) (int, string) {
	return snippet(path, query, width, func(w string) bool { return idx.Words[w] != nil }, literal)
}

// snippet is Snippet, taking has to report whether a word is indexed, and
// lit to match words only as written.
func snippet(path, query string, width int, has func(string) bool, lit bool) (int, string) {
	text, err := readNote(path)
	if err != nil {
		return 0, ""
	}
	key := fold
	if lit {
		key = literalKey
	}
	var terms []term
	for _, t := range parseQueryWith(query, key) {
		if !t.excluded {
			terms = append(terms, t)
		}
	}
	if len(terms) == 0 {
		return 0, ""
	}

	type token struct {
		line       int // index into lines
		span       [2]int
		word, stem string
		// also and alsoStem are the other word the token is indexed as,
		// and its stem, or "".
		also, alsoStem string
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
			raw := line[span[0]:span[1]]
			w, also := key(string(raw)), ""
			if bare := withoutFootnoteMark(raw); bare != nil {
				also = key(string(bare))
			}
			tokens = append(tokens, token{len(lines), span, w, stem(w), also, stem(also)})
		}
		lines = append(lines, line)
	}

	// found maps the terms matched on each line to whether they were matched
	// as typed.
	found := make([]map[int]bool, len(lines))
	type match struct {
		span    [2]int
		asTyped bool
	}
	matches := make([][]match, len(lines))
	for ti, t := range terms {
		qs := make([]queryWord, len(t.words))
		for j, w := range t.words {
			qs[j] = newQueryWord(w, has, lit)
		}
		for i := 0; i+len(t.words) <= len(tokens); i++ {
			ok, asTyped := true, true
			for j := range t.words {
				tok := tokens[i+j]
				match, exact := qs[j].match(tok.word, tok.stem)
				if !match && tok.also != "" {
					match, exact = qs[j].match(tok.also, tok.alsoStem)
				}
				if !match {
					ok = false
					break
				}
				asTyped = asTyped && exact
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
			found[l][ti] = found[l][ti] || asTyped
			matches[l] = append(matches[l], match{span, asTyped})
		}
	}

	// Required terms decide which notes match at all, so a line holding more
	// of them wins before the count of all terms is compared, and then, as
	// for notes, the count of terms written as typed.
	requiredOn := func(l int) int {
		n := 0
		for ti := range found[l] {
			if terms[ti].required {
				n++
			}
		}
		return n
	}
	exactOn := func(l int) int {
		n := 0
		for _, asTyped := range found[l] {
			if asTyped {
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
		if best < 0 {
			best = l
			continue
		}
		if r, rb := requiredOn(l), requiredOn(best); r != rb {
			if r > rb {
				best = l
			}
			continue
		}
		if n, nb := len(found[l]), len(found[best]); n != nb {
			if n > nb {
				best = l
			}
			continue
		}
		if exactOn(l) > exactOn(best) {
			best = l
		}
	}
	if best < 0 {
		return 0, ""
	}

	// The window starts at the first match written as typed, if there is one.
	ms := matches[best]
	sort.Slice(ms, func(i, j int) bool { return ms[i].span[0] < ms[j].span[0] })
	first := 0
	for i, m := range ms {
		if m.asTyped {
			first = i
			break
		}
	}
	start, end := ms[first].span[0], ms[first].span[1]
	for _, m := range ms[first+1:] {
		if m.span[1]-start > width-2 {
			break
		}
		end = max(end, m.span[1])
	}
	return best + 1, excerpt(lines[best], start, end, width)
}

// tokenSpans returns the [start, end) rune offsets of the tokens in line,
// split the same way as Tokenize. A mark that follows no letter or digit
// belongs to no word.
func tokenSpans(line []rune) [][2]int {
	var spans [][2]int
	start := -1
	for i, r := range line {
		if isSeparator(r) || start < 0 && unicode.IsMark(r) {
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
