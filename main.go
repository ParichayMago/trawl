// Command trawl indexes a folder of notes and searches it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"trawl/internal/index"
)

const usage = `trawl: search a folder of notes from the terminal.

Usage:
  trawl index [--index FILE] DIR     build the index for the notes in DIR
  trawl search [--index FILE] [-n N] WORD...
                                     list the notes that best match WORDs

The index is stored in %s
unless --index or the TRAWL_INDEX environment variable says otherwise.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, usage, defaultIndexPath())
		return 2
	}
	switch args[0] {
	case "index":
		return runIndex(args[1:], stdout, stderr)
	case "search":
		return runSearch(args[1:], stdout, stderr)
	case "help", "-h", "-help", "--help":
		fmt.Fprintf(stdout, usage, defaultIndexPath())
		return 0
	default:
		fmt.Fprintf(stderr, "trawl: unknown command %q\n\n", args[0])
		fmt.Fprintf(stderr, usage, defaultIndexPath())
		return 2
	}
}

// defaultIndexPath is where the index lives when neither --index nor
// TRAWL_INDEX is given: a trawl folder inside the user's cache directory.
func defaultIndexPath() string {
	if p := os.Getenv("TRAWL_INDEX"); p != "" {
		return p
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "trawl", "index.gob")
}

// parseInterspersed lets flags appear before, between or after positional
// arguments, e.g. "trawl search tax -n 5". Everything after "--" is positional.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		consumed := len(args) - len(rest)
		if consumed > 0 && args[consumed-1] == "--" {
			return append(positional, rest...), nil
		}
		if len(rest) == 0 {
			return positional, nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func runIndex(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trawl index", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexPath := fs.String("index", defaultIndexPath(), "index `file` to write")
	dirs, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(dirs) != 1 {
		fmt.Fprintln(stderr, "usage: trawl index [--index FILE] DIR")
		return 2
	}

	warn := func(path string, err error) {
		fmt.Fprintf(stderr, "trawl: skipping %s: %v\n", path, err)
	}
	idx, err := index.Build(dirs[0], warn)
	if err != nil {
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 1
	}
	if err := idx.Save(*indexPath); err != nil {
		fmt.Fprintf(stderr, "trawl: writing index: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Indexed %d notes from %s into %s\n", len(idx.Docs), idx.Root, *indexPath)
	return 0
}

func runSearch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trawl search", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexPath := fs.String("index", defaultIndexPath(), "index `file` to read")
	limit := fs.Int("n", 10, "show at most `N` notes (0 for all)")
	words, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	query := strings.Join(words, " ")
	if len(index.Tokenize(query)) == 0 {
		fmt.Fprintln(stderr, "usage: trawl search [--index FILE] [-n N] WORD...")
		return 2
	}

	idx, err := index.Load(*indexPath)
	if errors.Is(err, index.ErrNoIndex) {
		fmt.Fprintf(stderr, "trawl: no index at %s; run \"trawl index DIR\" first\n", *indexPath)
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 1
	}

	results := idx.Search(query, *limit)
	if len(results) == 0 {
		fmt.Fprintln(stderr, "No matching notes.")
		return 1
	}
	for _, r := range results {
		line, snippet := index.Snippet(r.Path, query, 100)
		if line == 0 {
			// The note changed or vanished since indexing; there is no line to point at.
			fmt.Fprintf(stdout, "%6.2f  %s\n", r.Score, r.Path)
			continue
		}
		fmt.Fprintf(stdout, "%6.2f  %s:%d\n", r.Score, r.Path, line)
		fmt.Fprintf(stdout, "        %s\n", snippet)
	}
	return 0
}
