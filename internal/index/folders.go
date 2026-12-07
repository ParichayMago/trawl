package index

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// FolderPattern turns a folder as given to trawl search into a pattern for
// Options.Folders. A folder written as an absolute path, or starting with
// "." or "..", is taken relative to cwd and must lie inside the notes
// folder; any other is taken relative to the notes folder. The pattern for
// the notes folder itself is "".
func (idx *Index) FolderPattern(folder, cwd string) (string, error) {
	f := filepath.Clean(folder)
	if filepath.IsAbs(f) || f == "." || f == ".." || strings.HasPrefix(f, ".."+string(filepath.Separator)) ||
		strings.HasPrefix(folder, "."+string(filepath.Separator)) {
		if !filepath.IsAbs(f) {
			f = filepath.Join(cwd, f)
		}
		rel, err := filepath.Rel(idx.Root, f)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("%s is not inside the notes folder %s", folder, idx.Root)
		}
		f = rel
	}
	pattern := strings.Trim(filepath.ToSlash(f), "/")
	if pattern == "." {
		pattern = ""
	}
	for _, seg := range strings.Split(pattern, "/") {
		if _, err := path.Match(seg, ""); err != nil {
			return "", fmt.Errorf("%s is not a valid folder pattern", folder)
		}
	}
	return pattern, nil
}

// inFolder reports whether the note at rel, a slash-separated path relative
// to the notes folder, lies anywhere under a folder matching pattern. Each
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

// HasFolder reports whether any note lies under a folder matching pattern.
func (idx *Index) HasFolder(pattern string) bool {
	for _, d := range idx.Docs {
		if inFolder(d.Path, pattern) {
			return true
		}
	}
	return false
}
