package index

import (
	"path"
	"regexp"
	"strings"
)

var (
	frontMatterTitle = regexp.MustCompile(`^(?i:title)\s*:\s*(.*?)\s*$`)
	atxHeading       = regexp.MustCompile(`^ {0,3}#{1,6}(?:\s+(.*?))?(?:\s+#+)?\s*$`)
	codeFence        = regexp.MustCompile("^ {0,3}(```|~~~)")
)

// noteTitle finds the title of a note: the title field of the front matter
// block that opens the note (between two "---" lines), or else the first
// Markdown heading outside code blocks. It returns the title and the 1-based
// line it is on, or "" and 0 if the note has neither.
func noteTitle(text string) (string, int) {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	start := 0
	if len(lines) > 0 && lines[0] == "---" {
		for end := 1; end < len(lines); end++ {
			if lines[end] != "---" && lines[end] != "..." {
				continue
			}
			for i := 1; i < end; i++ {
				m := frontMatterTitle.FindStringSubmatch(lines[i])
				if m == nil {
					continue
				}
				if t := unquote(m[1]); t != "" && t != "|" && t != ">" {
					return t, i + 1
				}
				break
			}
			start = end + 1
			break
		}
	}
	fence := ""
	for i := start; i < len(lines); i++ {
		if m := codeFence.FindStringSubmatch(lines[i]); m != nil {
			switch fence {
			case "":
				fence = m[1]
			case m[1]:
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if m := atxHeading.FindStringSubmatch(lines[i]); m != nil && m[1] != "" {
			return m[1], i + 1
		}
	}
	return "", 0
}

// unquote removes one pair of matching quotes around a YAML scalar.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// titleText is what a title search matches for a note: its title, or its
// file name without the extension when it has none.
func titleText(rel, text string) string {
	if t, _ := noteTitle(text); t != "" {
		return t
	}
	name := path.Base(rel)
	return strings.TrimSuffix(name, path.Ext(name))
}

// Title returns the 1-based number and text of the line holding the title of
// the note at path, as found by a title search. It returns 0 and "" if the
// note can't be read or has no title line, in which case title searches
// matched its file name.
func Title(path string) (int, string) {
	text, err := readNote(path)
	if err != nil {
		return 0, ""
	}
	_, n := noteTitle(text)
	if n == 0 {
		return 0, ""
	}
	return n, strings.TrimSpace(strings.Split(text, "\n")[n-1])
}
