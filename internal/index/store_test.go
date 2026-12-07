package index

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestLoadDamagedIndex(t *testing.T) {
	notes, transcripts := twoFolders(t)
	idx, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "index.gob")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(dir, "damaged.gob")
	load := func(data []byte) (*Index, error) {
		t.Helper()
		if err := os.WriteFile(damaged, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(damaged)
	}

	// Cut short anywhere, the file still names its folders unless the cut
	// falls inside the header at its start.
	header := -1
	for n := 0; n < len(data); n++ {
		_, err := load(data[:n])
		var bad *UnreadableError
		if !errors.As(err, &bad) || bad.Old {
			t.Fatalf("Load of the first %d of %d bytes = %v, want a damaged index", n, len(data), err)
		}
		switch {
		case bad.Roots != nil && !reflect.DeepEqual(bad.Roots, idx.Roots):
			t.Fatalf("Load of the first %d bytes names %v, want %v", n, bad.Roots, idx.Roots)
		case bad.Roots != nil && header < 0:
			header = n
		case bad.Roots == nil && header >= 0:
			t.Fatalf("Load of the first %d bytes names no folders, but of the first %d it did", n, header)
		}
	}
	if header < 0 || header > 1024 {
		t.Errorf("the folders are named only from byte %d of %d on", header, len(data))
	}

	// Any one byte changed is caught; none makes Load panic.
	for i := range data {
		changed := append([]byte(nil), data...)
		changed[i] ^= 0x5a
		loaded, err := load(changed)
		if err == nil && !reflect.DeepEqual(loaded.Roots, idx.Roots) {
			t.Fatalf("with byte %d changed, Load gives folders %v", i, loaded.Roots)
		}
		if err == nil && !reflect.DeepEqual(found(loaded.Search("permafrost", 0)), found(idx.Search("permafrost", 0))) {
			t.Fatalf("with byte %d changed, Load gives a different index", i)
		}
	}

	if _, err := load(data); err != nil {
		t.Fatalf("Load of the whole file = %v", err)
	}
}

func TestRebuild(t *testing.T) {
	notes, transcripts := twoFolders(t)
	away := transcripts + ".away"
	os.Rename(transcripts, away)
	idx, ch, err := Rebuild([]string{notes, transcripts}, nil)
	if err != nil || len(ch.Offline) != 1 || ch.Added != 3 {
		t.Fatalf("Rebuild = %+v, %v; want 3 notes added and 1 folder offline", ch, err)
	}
	os.Rename(away, transcripts)
	if ch, err := idx.Update(nil); err != nil || ch.Added != 3 || len(ch.Offline) != 0 {
		t.Fatalf("Update once back = %+v, %v; want its 3 notes added", ch, err)
	}
	fresh, _ := Build([]string{notes, transcripts}, nil)
	sameIndex(t, idx, fresh)

	os.Rename(notes, notes+".away")
	os.Rename(transcripts, away)
	if _, _, err := Rebuild([]string{notes, transcripts}, nil); err == nil {
		t.Error("Rebuild succeeded with no folder to read")
	}
}

func TestCheckTimes(t *testing.T) {
	notes, transcripts := twoFolders(t)
	idx, err := Build([]string{notes, transcripts}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "index.gob")
	if err := idx.Save(path); err != nil {
		t.Fatal(err)
	}
	built := slices.Clone(idx.Scanned)

	// A later check of the notes alone, with the transcripts offline.
	idx.Scanned[0] += 1e9
	if err := idx.SaveCheckTimes(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.CaughtUp(0).Equal(idx.CaughtUp(0)) || !loaded.CaughtUp(1).Equal(time.Unix(0, built[1])) {
		t.Errorf("caught up %v and %v, want %v and %v", loaded.CaughtUp(0), loaded.CaughtUp(1), idx.CaughtUp(0), time.Unix(0, built[1]))
	}
	if loaded.Notes(0) != 3 || loaded.Notes(1) != 3 {
		t.Errorf("Notes = %d, %d; want 3, 3", loaded.Notes(0), loaded.Notes(1))
	}

	// Times recorded for other folders, or garbled, are ignored.
	other, _ := Build([]string{notes}, nil)
	other.Scanned[0] += 5e9
	other.SaveCheckTimes(path)
	if loaded, _ := Load(path); !loaded.CaughtUp(0).Equal(time.Unix(0, built[0])) {
		t.Errorf("times for other folders were used")
	}
	os.WriteFile(path+".checked", []byte("garbage"), 0o644)
	if _, err := Load(path); err != nil {
		t.Errorf("Load with garbled check times = %v", err)
	}
}
