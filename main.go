// Command trawl indexes a folder of notes and searches it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"trawl/internal/index"
)

const usage = `trawl: search a folder of notes from the terminal.

Usage:
  trawl index [--index FILE] [--skipped] DIR...
                                     build one index for the notes in all
                                     the DIRs;
                                     --skipped lists files left out and why;
                                     needed once: each search first reads
                                     the notes added or changed since and
                                     drops the deleted ones
  trawl search [--index FILE] [-n N] [--title] [--exact] [--tag TAG]...
               [--from DATE] [--to DATE] [--in FOLDER]...
               [--changed WHEN] [+|-]WORD... [+|-]"PHRASE"...
                                     list the notes that best match WORDs
                                     or their other forms (glacier finds
                                     glaciers), those with WORDs as typed
                                     first; a WORD in no note is replaced
                                     by the closest one that is (permafrsot
                                     by permafrost); every note listed
                                     contains each quoted PHRASE, its words
                                     in a row, and each +WORD, and none of
                                     the -WORDs or -PHRASEs;
                                     --title looks only at note titles;
                                     --exact matches WORDs only as typed,
                                     ignoring case alone: no other accents
                                     or umlaut spellings, no other forms,
                                     no corrections;
                                     --tag looks only at notes tagged TAG;
                                     --from and --to only at notes dated
                                     within that span (DATE is a year, month
                                     or day: 2019, 2019-03 or 2019-03-12);
                                     --in only at notes under FOLDER, which
                                     counts from each indexed DIR and may
                                     use * for one folder, ** for any number;
                                     --changed only at notes changed since
                                     WHEN (today, 3d, 2w or a DATE), newest
                                     first, with the time each was changed;
                                     with --tag, --from, --to, --in or
                                     --changed and no WORDs, every such note
                                     is listed
  trawl status [--index FILE]
                                     show where the index is and how big,
                                     and for each folder it covers how many
                                     notes it holds, when it was last caught
                                     up with and whether it can be read now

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
	case "status":
		return runStatus(args[1:], time.Now(), stdout, stderr)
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
// arguments, e.g. "trawl search tax -n 5". Everything after "--" is
// positional, and so is any argument before it that isWord, if non-nil,
// accepts even though it starts with "-".
func parseInterspersed(fs *flag.FlagSet, args []string, isWord func(string) bool) ([]string, error) {
	var positional []string
	for {
		cut := len(args)
		for i, a := range args {
			if a == "--" || isWord == nil {
				break
			}
			if isWord(a) {
				cut = i
				break
			}
		}
		rest := args[:cut]
		for {
			if err := fs.Parse(rest); err != nil {
				return nil, err
			}
			left := fs.Args()
			consumed := len(rest) - len(left)
			if consumed > 0 && rest[consumed-1] == "--" {
				return append(positional, left...), nil
			}
			if len(left) == 0 {
				break
			}
			positional = append(positional, left[0])
			rest = left[1:]
		}
		if cut == len(args) {
			return positional, nil
		}
		positional = append(positional, args[cut])
		args = args[cut+1:]
	}
}

// unknownFlag reports whether arg looks like a single-dash flag that fs
// doesn't define, such as -methane, which search takes as a word to rule out.
func unknownFlag(fs *flag.FlagSet) func(string) bool {
	return func(arg string) bool {
		if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
			return false
		}
		name, _, _ := strings.Cut(arg[1:], "=")
		return fs.Lookup(name) == nil && name != "h" && name != "help"
	}
}

func runIndex(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trawl index", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexPath := fs.String("index", defaultIndexPath(), "index `file` to write")
	listSkipped := fs.Bool("skipped", false, "list every file left out of the index and why")
	dirs, err := parseInterspersed(fs, args, nil)
	if err != nil {
		return 2
	}
	if len(dirs) == 0 {
		fmt.Fprintln(stderr, "usage: trawl index [--index FILE] [--skipped] DIR...")
		return 2
	}

	skippedFiles, unreadableDirs := 0, 0
	onSkip := func(s index.Skip) {
		skippedFiles += s.Files
		if s.Files == 0 {
			unreadableDirs++
		}
		line := describeSkip(s)
		switch {
		case *listSkipped:
			fmt.Fprintln(stdout, line)
		case s.Err != nil:
			fmt.Fprintf(stderr, "trawl: skipping %s\n", line)
		}
	}
	idx, err := index.Build(dirs, onSkip)
	if err != nil {
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 1
	}
	if err := idx.Save(*indexPath); err != nil {
		fmt.Fprintf(stderr, "trawl: writing index: %v\n", err)
		return 1
	}
	if len(idx.Roots) == 1 {
		fmt.Fprintf(stdout, "Indexed %d %s from %s into %s\n", len(idx.Docs), plural(len(idx.Docs), "note", "notes"), idx.Roots[0], *indexPath)
	} else {
		perRoot := make([]int, len(idx.Roots))
		for _, d := range idx.Docs {
			perRoot[d.Root]++
		}
		var from []string
		for i, r := range idx.Roots {
			from = append(from, fmt.Sprintf("%d from %s", perRoot[i], r))
		}
		fmt.Fprintf(stdout, "Indexed %d %s into %s: %s\n", len(idx.Docs), plural(len(idx.Docs), "note", "notes"), *indexPath, strings.Join(from, ", "))
	}
	if skippedFiles > 0 || unreadableDirs > 0 {
		msg := fmt.Sprintf("Skipped %d %s", skippedFiles, plural(skippedFiles, "file", "files"))
		if unreadableDirs > 0 {
			msg += fmt.Sprintf(" and %d %s that could not be read", unreadableDirs, plural(unreadableDirs, "folder", "folders"))
		}
		if !*listSkipped {
			msg += "; add --skipped to see which and why"
		}
		fmt.Fprintln(stdout, msg+".")
	}
	return 0
}

// describeSkip formats a skipped entry as "path: reason", with a trailing
// slash on folders and the underlying error, if any, after the reason.
func describeSkip(s index.Skip) string {
	path := s.Path
	if s.Dir {
		path += string(filepath.Separator)
	}
	line := path + ": " + s.Reason
	if s.Err != nil {
		err := s.Err
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		line += ": " + err.Error()
	}
	return line
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// searchQuery joins the search arguments into one query. The shell removes
// the quotes from `trawl search "ice core"` but passes the words as a single
// argument, so an argument holding several words becomes a quoted phrase,
// keeping any leading "+" or "-": -"ice core" reaches trawl as "-ice core".
// Quotes that reach trawl, as in '"ice core" greenland', are kept as typed.
func searchQuery(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		sign, rest := "", a
		if strings.HasPrefix(a, "+") || strings.HasPrefix(a, "-") {
			sign, rest = a[:1], a[1:]
		}
		if !strings.Contains(rest, `"`) && len(index.Tokenize(rest)) > 1 {
			a = sign + `"` + rest + `"`
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
}

const searchUsage = `usage: trawl search [--index FILE] [-n N] [--title] [--exact] [--tag TAG]... [--from DATE] [--to DATE] [--in FOLDER]... [--changed WHEN] [+|-]WORD... [+|-]"PHRASE"...`

// multiFlag collects the values of a flag that may be given more than once.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// loadCurrent loads the index at indexPath and brings it up to date with the
// indexed folders, reading only the notes added or changed since it was last
// brought up to date and dropping the deleted ones, then saves it if
// anything changed. An index that cannot be read, because another version
// of trawl wrote it or it is damaged, is built again from scratch for the
// folders it names. It reports any problem to stderr, including folders
// that cannot be read and so are left out of the search, and returns false
// if there is no index to search.
func loadCurrent(indexPath string, stderr io.Writer) (*index.Index, bool) {
	onSkip := func(s index.Skip) {
		if s.Err != nil {
			fmt.Fprintf(stderr, "trawl: skipping %s\n", describeSkip(s))
		}
	}
	idx, err := index.Load(indexPath)
	var bad *index.UnreadableError
	changed := false
	switch {
	case errors.Is(err, index.ErrNoIndex):
		fmt.Fprintf(stderr, "trawl: no index at %s; run \"trawl index DIR...\" first\n", indexPath)
		return nil, false
	case errors.As(err, &bad) && len(bad.Roots) == 0:
		fmt.Fprintf(stderr, "trawl: the index %s %s and doesn't say which folders it covers; run \"trawl index DIR...\" to build it again\n", indexPath, bad.Problem())
		return nil, false
	case errors.As(err, &bad):
		// The index only mirrors the notes, so it can always be made again.
		fmt.Fprintf(stderr, "trawl: the index %s %s; building it again from %s\n", indexPath, bad.Problem(), strings.Join(bad.Roots, " and "))
		var ch index.Changes
		if idx, ch, err = index.Rebuild(bad.Roots, onSkip); err != nil {
			fmt.Fprintf(stderr, "trawl: %v\n", err)
			return nil, false
		}
		for _, err := range ch.Offline {
			fmt.Fprintf(stderr, "trawl: %v; searching the other folders\n", err)
		}
		changed = true
	case err != nil:
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return nil, false
	default:
		ch, err := idx.Update(onSkip)
		if err != nil {
			fmt.Fprintf(stderr, "trawl: %v\n", err)
			return nil, false
		}
		changed = ch.Any()
		for _, err := range ch.Offline {
			fmt.Fprintf(stderr, "trawl: %v; searching the other folders\n", err)
		}
	}
	// The index in memory is current either way, so a failure here only
	// means the next search reads the same notes again.
	if changed {
		if err := idx.Save(indexPath); err != nil {
			fmt.Fprintf(stderr, "trawl: saving the updated index: %v\n", err)
		}
	} else {
		// Only the times of catching up changed; trawl status shows them.
		idx.SaveCheckTimes(indexPath)
	}
	return idx, true
}

func runSearch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trawl search", flag.ContinueOnError)
	fs.SetOutput(stderr)
	indexPath := fs.String("index", defaultIndexPath(), "index `file` to read")
	limit := fs.Int("n", 10, "show at most `N` notes (0 for all)")
	titles := fs.Bool("title", false, "look only at note titles: the front matter title, else the first heading, else the file name")
	var tags, folders multiFlag
	fs.Var(&tags, "tag", "look only at notes tagged `TAG` in their front matter (repeat for several)")
	from := fs.String("from", "", "look only at notes dated on or after `DATE` (2019, 2019-03 or 2019-03-12)")
	to := fs.String("to", "", "look only at notes dated on or before `DATE` (2021 means to the end of 2021)")
	fs.Var(&folders, "in", "look only at notes under `FOLDER`, relative to each indexed folder; * matches any one folder and ** any number (repeat for several)")
	exact := fs.Bool("exact", false, "match words only as typed, ignoring case alone: no other accents, umlaut spellings, word forms or corrections")
	changed := fs.String("changed", "", "look only at notes changed since `WHEN`: today, 3d or 2w (counting today), or a date such as 2026-12-01; newest first")
	words, err := parseInterspersed(fs, args, unknownFlag(fs))
	if err != nil {
		return 2
	}
	first, last, err := index.DateRange(*from, *to)
	if err != nil {
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 2
	}
	var since time.Time
	if *changed != "" {
		if since, err = index.ChangedSince(*changed, time.Now()); err != nil {
			fmt.Fprintf(stderr, "trawl: --changed: %v\n", err)
			return 2
		}
	}
	query := searchQuery(words)
	filtered := len(tags) > 0 || first != "" || last != "" || len(folders) > 0 || !since.IsZero()
	listing := filtered && !index.Searchable(query)
	switch {
	case listing:
		// Every note that passes the filters is wanted unless -n says otherwise.
		limitSet := false
		fs.Visit(func(f *flag.Flag) { limitSet = limitSet || f.Name == "n" })
		if !limitSet {
			*limit = 0
		}
	case len(index.Tokenize(query)) == 0:
		fmt.Fprintln(stderr, searchUsage)
		return 2
	case !index.Searchable(query):
		fmt.Fprintln(stderr, "trawl: give at least one word or phrase to look for, not only ones to leave out")
		fmt.Fprintln(stderr, searchUsage)
		return 2
	}

	idx, ok := loadCurrent(*indexPath, stderr)
	if !ok {
		return 1
	}

	for _, t := range tags {
		if !idx.HasTag(t) {
			fmt.Fprintf(stderr, "trawl: no note is tagged %q\n", t)
			return 1
		}
	}
	cwd, _ := os.Getwd()
	var patterns []index.Folder
	for _, f := range folders {
		p, err := idx.FolderPattern(f, cwd)
		if err != nil {
			fmt.Fprintf(stderr, "trawl: --in: %v\n", err)
			return 2
		}
		if !idx.HasFolder(p) {
			in := strings.Join(idx.Roots, " or ")
			if p.Root >= 0 {
				in = idx.Roots[p.Root]
			}
			fmt.Fprintf(stderr, "trawl: no notes under %s in %s", f, in)
			if p.Pattern != "" && !strings.ContainsAny(p.Pattern, "*?[") {
				base := path.Base(p.Pattern)
				fmt.Fprintf(stderr, "; for folders named %s at any depth use --in '**/%s'", base, base)
			}
			fmt.Fprintln(stderr)
			return 1
		}
		patterns = append(patterns, p)
	}

	if !*exact {
		var fixes []index.Correction
		query, fixes = idx.Correct(query, *titles)
		for _, f := range fixes {
			fmt.Fprintf(stderr, "No note has %q; showing %q instead.\n", f.From, f.To)
		}
	}
	show := func(path string) (int, string) { return idx.Snippet(path, query, 100, *exact) }
	if *titles || listing {
		show = index.Title
	}
	results := idx.Find(query, index.Options{Titles: *titles, Tags: tags, From: first, To: last, Folders: patterns, Since: since, Literal: *exact}, *limit)
	if len(results) == 0 {
		fmt.Fprintln(stderr, "No matching notes.")
		return 1
	}
	for _, r := range results {
		// Notes ordered by when they changed show that time instead of a
		// score, and a listing, which has no scores, shows each note's date.
		score := fmt.Sprintf("%6.2f", r.Score)
		switch {
		case !since.IsZero():
			score = r.Modified.Local().Format("2006-01-02 15:04")
		case listing:
			score = fmt.Sprintf("%-10s", r.Date)
		}
		line, snippet := show(r.Path)
		if line == 0 {
			// The note changed or vanished since indexing, or its title is
			// its file name; there is no line to point at.
			fmt.Fprintf(stdout, "%s  %s\n", score, r.Path)
			continue
		}
		fmt.Fprintf(stdout, "%s  %s:%d\n", score, r.Path, line)
		fmt.Fprintf(stdout, "        %s\n", snippet)
	}
	return 0
}

func runStatus(args []string, now time.Time, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("trawl status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	indexPath := flags.String("index", defaultIndexPath(), "index `file` to describe")
	rest, err := parseInterspersed(flags, args, nil)
	if err != nil {
		return 2
	}
	if len(rest) > 0 {
		fmt.Fprintln(stderr, "usage: trawl status [--index FILE]")
		return 2
	}

	info, err := os.Stat(*indexPath)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stdout, "No index at %s yet; run \"trawl index DIR...\" to build one.\n", *indexPath)
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Index file: %s, %s, written %s\n", *indexPath, byteSize(info.Size()), when(info.ModTime(), now))

	idx, err := index.Load(*indexPath)
	var bad *index.UnreadableError
	switch {
	case errors.As(err, &bad) && len(bad.Roots) > 0:
		fmt.Fprintf(stdout, "\nThe index %s; the next search builds it again from %s.\n", bad.Problem(), strings.Join(bad.Roots, " and "))
		return 1
	case errors.As(err, &bad):
		fmt.Fprintf(stdout, "\nThe index %s and doesn't say which folders it covers; run \"trawl index DIR...\" to build it again.\n", bad.Problem())
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "trawl: %v\n", err)
		return 1
	}

	folderWidth, notesWidth := len("Folder"), len("Notes")
	for i, root := range idx.Roots {
		folderWidth = max(folderWidth, len(root))
		notesWidth = max(notesWidth, len(strconv.Itoa(idx.Notes(i))))
	}
	fmt.Fprintf(stdout, "\n%-*s  %*s  %s\n", folderWidth, "Folder", notesWidth, "Notes", "Last caught up")
	for i, root := range idx.Roots {
		fmt.Fprintf(stdout, "%-*s  %*d  %s\n", folderWidth, root, notesWidth, idx.Notes(i), when(idx.CaughtUp(i), now))
		if err := readableFolder(root); err != nil {
			fmt.Fprintf(stdout, "  cannot be read now: %v; searches leave it out until it can\n", err)
		}
	}
	fmt.Fprintf(stdout, "\n%d %s in %d %s.\n", len(idx.Docs), plural(len(idx.Docs), "note", "notes"), len(idx.Roots), plural(len(idx.Roots), "folder", "folders"))
	return 0
}

// readableFolder returns why dir cannot be searched, or nil if it can.
func readableFolder(dir string) error {
	f, err := os.Open(dir)
	if err == nil {
		_, err = f.ReadDir(1)
		f.Close()
		if err == io.EOF {
			err = nil
		}
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err
}

// when formats t as a local date and time followed by how long before now
// it was, as in "2026-12-07 14:32 (5 minutes ago)".
func when(t, now time.Time) string {
	if t.Unix() <= 0 {
		return "never"
	}
	ago := now.Sub(t)
	var rel string
	switch {
	case ago < time.Minute:
		rel = "just now"
	case ago < time.Hour:
		n := int(ago / time.Minute)
		rel = fmt.Sprintf("%d %s ago", n, plural(n, "minute", "minutes"))
	case ago < 48*time.Hour:
		n := int(ago / time.Hour)
		rel = fmt.Sprintf("%d %s ago", n, plural(n, "hour", "hours"))
	default:
		n := int(ago / (24 * time.Hour))
		rel = fmt.Sprintf("%d days ago", n)
	}
	return t.Local().Format("2006-01-02 15:04") + " (" + rel + ")"
}

// byteSize formats a file size the way most file managers do, as in
// "12.3 MB".
func byteSize(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d %s", n, plural(int(n), "byte", "bytes"))
	}
	f, unit := float64(n)/1000, "kB"
	for _, u := range []string{"MB", "GB", "TB"} {
		if f < 1000 {
			break
		}
		f, unit = f/1000, u
	}
	return fmt.Sprintf("%.1f %s", f, unit)
}
