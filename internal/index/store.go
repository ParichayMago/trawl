package index

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// fileHeader starts an index file, ahead of the index itself, so that the
// folders an index covers can be read back even when the rest of the file
// is damaged or comes from a different version of trawl. Indexes before
// version 11 had no header, but began with an Index, whose Version and Roots
// a fileHeader also picks up, and Root, where they kept their one folder.
type fileHeader struct {
	Version int
	Roots   []string
	Root    string
	Size    int64  // length of the gob-encoded Index that follows
	Sum     uint32 // its CRC-32 (IEEE)
}

// Save writes the index to path, creating parent directories as needed. The
// file is replaced atomically so a failed run never leaves a broken index.
func (idx *Index) Save(path string) error {
	var body bytes.Buffer
	if err := gob.NewEncoder(&body).Encode(idx); err != nil {
		return err
	}
	h := fileHeader{Version: formatVersion, Roots: idx.Roots, Size: int64(body.Len()), Sum: crc32.ChecksumIEEE(body.Bytes())}
	return writeAtomically(path, func(w io.Writer) error {
		if err := gob.NewEncoder(w).Encode(&h); err != nil {
			return err
		}
		_, err := w.Write(body.Bytes())
		return err
	})
}

// ErrNoIndex is returned by Load when no index file exists yet.
var ErrNoIndex = errors.New("no index found")

// UnreadableError is returned by Load for an index file it cannot use: one
// written by a different version of trawl, or one that is cut short or
// otherwise damaged. Roots tells which folders to build it again from, if
// the file still says.
type UnreadableError struct {
	Path  string
	Roots []string
	Old   bool  // written by a different version of trawl
	Err   error // what is wrong with a damaged file
}

// Problem says what is wrong with the index, as in "is damaged (unexpected
// EOF)".
func (e *UnreadableError) Problem() string {
	if e.Old {
		return "was written by a different version of trawl"
	}
	return fmt.Sprintf("is damaged (%v)", e.Err)
}

func (e *UnreadableError) Error() string {
	return fmt.Sprintf("index %s %s; run trawl index again", e.Path, e.Problem())
}

func (e *UnreadableError) Unwrap() error { return e.Err }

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
	// A bufio.Reader is an io.ByteReader, so the gob decoder reads no
	// further than the header from it.
	r := bufio.NewReader(f)
	var h fileHeader
	if err := gob.NewDecoder(r).Decode(&h); err != nil {
		return nil, &UnreadableError{Path: path, Err: err}
	}
	roots := h.Roots
	if len(roots) == 0 && h.Root != "" {
		roots = []string{h.Root}
	}
	if h.Version != formatVersion {
		return nil, &UnreadableError{Path: path, Roots: roots, Old: true}
	}
	damaged := func(err error) error {
		return &UnreadableError{Path: path, Roots: roots, Err: err}
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if h.Size < 0 || h.Size > info.Size() {
		return nil, damaged(io.ErrUnexpectedEOF)
	}
	body := make([]byte, h.Size)
	if _, err := io.ReadFull(r, body); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, damaged(err)
	}
	if crc32.ChecksumIEEE(body) != h.Sum {
		return nil, damaged(errors.New("checksum mismatch"))
	}
	var idx Index
	if err := gob.NewDecoder(bytes.NewReader(body)).Decode(&idx); err != nil {
		return nil, damaged(err)
	}
	if err := idx.check(); err != nil {
		return nil, damaged(err)
	}
	if !slices.Equal(idx.Roots, h.Roots) {
		return nil, damaged(errors.New("header names other folders"))
	}
	idx.loadCheckTimes(path)
	return &idx, nil
}

// checkTimes is what SaveCheckTimes writes beside an index file: when each
// folder was last caught up with.
type checkTimes struct {
	Roots   []string
	Scanned []int64
}

func checkTimesPath(path string) string { return path + ".checked" }

// SaveCheckTimes records when each folder was last caught up with, in a
// small file beside the index file at path, so that a search that finds
// nothing to change need not write the whole index again. Load picks the
// times up again.
func (idx *Index) SaveCheckTimes(path string) error {
	return writeAtomically(checkTimesPath(path), func(w io.Writer) error {
		return gob.NewEncoder(w).Encode(checkTimes{Roots: idx.Roots, Scanned: idx.Scanned})
	})
}

// loadCheckTimes takes the times SaveCheckTimes recorded for the index file
// at path where they are later than the index's own. A missing or unreadable
// file, or one for other folders, is ignored.
//
// Using a later time for Scanned is safe because Update reads again every
// note modified too close to the last scan, and any note it reads makes it
// report a change, so the index file is saved in full instead.
func (idx *Index) loadCheckTimes(path string) {
	f, err := os.Open(checkTimesPath(path))
	if err != nil {
		return
	}
	defer f.Close()
	var c checkTimes
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&c) != nil || !slices.Equal(c.Roots, idx.Roots) || len(c.Scanned) != len(idx.Scanned) {
		return
	}
	for i, t := range c.Scanned {
		idx.Scanned[i] = max(idx.Scanned[i], t)
	}
}

// writeAtomically replaces the file at path with what write writes,
// creating parent directories as needed, so that a failed run never leaves
// a broken file.
func writeAtomically(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".trawl-index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriter(tmp)
	if err := write(w); err != nil {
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

// CaughtUp returns when the folder Roots[root] was last caught up with by
// Build or Update.
func (idx *Index) CaughtUp(root int) time.Time {
	return time.Unix(0, idx.Scanned[root])
}

// Notes returns how many notes the index holds from the folder Roots[root].
func (idx *Index) Notes(root int) int {
	n := 0
	for _, d := range idx.Docs {
		if d.Root == root {
			n++
		}
	}
	return n
}

// check reports whether the index hangs together, so that a damaged one is
// caught when it is loaded rather than when it is searched.
func (idx *Index) check() error {
	if idx.Version != formatVersion || len(idx.Roots) == 0 || len(idx.Scanned) != len(idx.Roots) {
		return errors.New("bad header fields")
	}
	for _, d := range idx.Docs {
		if d.Root < 0 || d.Root >= len(idx.Roots) {
			return fmt.Errorf("note %s in folder %d of %d", d.Path, d.Root, len(idx.Roots))
		}
	}
	for _, words := range []map[string]*Postings{idx.Words, idx.TitleWords} {
		for w, ps := range words {
			if ps == nil || len(ps.Docs) == 0 || len(ps.Counts) != len(ps.Docs) || len(ps.Ends) != len(ps.Docs) {
				return fmt.Errorf("bad postings for %q", w)
			}
			start := int32(0)
			for i, doc := range ps.Docs {
				// Each offset takes at least one byte of Gaps.
				end := ps.Ends[i]
				if doc < 0 || int(doc) >= len(idx.Docs) || i > 0 && doc <= ps.Docs[i-1] ||
					end < start || ps.Counts[i] < 1 || ps.Counts[i] > end-start {
					return fmt.Errorf("bad postings for %q", w)
				}
				start = end
			}
			if int(start) != len(ps.Gaps) {
				return fmt.Errorf("bad postings for %q", w)
			}
		}
	}
	return nil
}

// Rebuild makes an index of the folders in roots from scratch, like Build,
// except that a folder that cannot be read is reported in Changes.Offline
// and its notes are added by a later Update once it can be. It fails only if
// no folder can be read.
func Rebuild(roots []string, skipped func(Skip)) (*Index, Changes, error) {
	idx := &Index{
		Version:    formatVersion,
		Roots:      roots,
		Scanned:    make([]int64, len(roots)),
		Words:      make(map[string]*Postings),
		TitleWords: make(map[string]*Postings),
	}
	ch, err := idx.Update(skipped)
	if err != nil {
		return nil, ch, err
	}
	return idx, ch, nil
}
