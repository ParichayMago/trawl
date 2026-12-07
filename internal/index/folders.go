package index

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// Folder is a folder to search in, as FolderPattern makes it for
// Options.Folders.
type Folder struct {
	// Root is which of Index.Roots the folder lies in, or -1 if Pattern
	// counts from each of them.
	Root int
	// Pattern is a slash-separated path relative to the indexed folder, as
	// inFolder takes it; "" is the indexed folder itself.
	Pattern string
}

// has reports whether the note doc lies under f.
func (f Folder) has(doc Doc) bool {
	return (f.Root < 0 || f.Root == doc.Root) && inFolder(doc.Path, f.Pattern)
}

// FolderPattern turns a folder as given to trawl search into a Folder for
// Options.Folders. A folder written as an absolute path, or starting with
// "." or "..", is taken relative to cwd and must lie inside one of the
// indexed folders, or be one; any other counts from each indexed folder.
func (idx *Index) FolderPattern(folder, cwd string) (Folder, error) {
	f := filepath.Clean(folder)
	root := -1
	if filepath.IsAbs(f) || f == "." || f == ".." || strings.HasPrefix(f, ".."+string(filepath.Separator)) ||
		strings.HasPrefix(folder, "."+string(filepath.Separator)) {
		if !filepath.IsAbs(f) {
			f = filepath.Join(cwd, f)
		}
		for i, r := range idx.Roots {
			if r == f || within(r, f) {
				root = i
				break
			}
		}
		if root < 0 {
			where := "the notes folder " + idx.Roots[0]
			if len(idx.Roots) > 1 {
				where = "any of the indexed folders " + strings.Join(idx.Roots, ", ")
			}
			return Folder{}, fmt.Errorf("%s is not inside %s", folder, where)
		}
		f, _ = filepath.Rel(idx.Roots[root], f)
	}
	pattern := strings.Trim(filepath.ToSlash(f), "/")
	if pattern == "." {
		pattern = ""
	}
	for _, seg := range strings.Split(pattern, "/") {
		if _, err := path.Match(seg, ""); err != nil {
			return Folder{}, fmt.Errorf("%s is not a valid folder pattern", folder)
		}
	}
	return Folder{Root: root, Pattern: pattern}, nil
}

// inFolder reports whether the note at rel, a slash-separated path relative
// to its indexed folder, lies anywhere under a folder matching pattern. Each
// part of pattern names one folder and may use the wildcards of path.Match,
// such as "*"; a part that is "**" stands for any number of folders,
// including none. Case is ignored.
func inFolder(rel, pattern string) bool {
	if pattern == "" {
		return true
	}
	dirs := strings.Split(strings.ToLower(path.Dir(rel)), "/")
	if dirs[0] == "." {
		dirs = nil
	}
	return matchDirs(strings.Split(strings.ToLower(pattern), "/"), dirs)
}

// matchDirs reports whether pattern matches dirs or a leading part of it.
func matchDirs(pattern, dirs []string) bool {
	if len(pattern) == 0 {
		return true
	}
	if pattern[0] == "**" {
		for i := 0; i <= len(dirs); i++ {
			if matchDirs(pattern[1:], dirs[i:]) {
				return true
			}
		}
		return false
	}
	if len(dirs) == 0 {
		return false
	}
	if ok, _ := path.Match(pattern[0], dirs[0]); !ok {
		return false
	}
	return matchDirs(pattern[1:], dirs[1:])
}

// HasFolder reports whether any note that can be searched lies under f.
func (idx *Index) HasFolder(f Folder) bool {
	for _, d := range idx.Docs {
		if idx.online(d) && f.has(d) {
			return true
		}
	}
	return false
}
