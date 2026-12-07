package index

import (
	"regexp"
	"strings"
)

var frontMatterTags = regexp.MustCompile(`^(?i:tags?)\s*:\s*(.*?)\s*$`)

// noteLines splits text into lines without line endings or trailing blanks.
func noteLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	return lines
}

// frontMatterEnd returns the index of the line closing the front matter
// block that opens lines with "---", or 0 if lines don't start with one.
func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || lines[0] != "---" {
		return 0
	}
	for end := 1; end < len(lines); end++ {
		if lines[end] == "---" || lines[end] == "..." {
			return end
		}
	}
	return 0
}

// noteTags returns the tags listed under "tags:" (or "tag:") in the front
// matter of a note, normalized by normTag and without repeats. Tags may be
// written inline, as "tags: [glaciology, interview]" or "tags: glaciology,
// interview", or as a list with one "- tag" per line.
func noteTags(text string) []string {
	lines := noteLines(text)
	end := frontMatterEnd(lines)
	for i := 1; i < end; i++ {
		m := frontMatterTags.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		var raw []string
		switch v := m[1]; {
		case strings.HasPrefix(v, "["):
			// A flow list may run over several lines until its "]".
			for j := i + 1; !strings.Contains(v, "]") && j < end; j++ {
				v += " " + strings.TrimSpace(lines[j])
			}
			v, _, _ = strings.Cut(v[1:], "]")
			raw = strings.Split(v, ",")
		case v == "":
			for j := i + 1; j < end; j++ {
				item := strings.TrimSpace(lines[j])
				if item == "" {
					continue
				}
				if item != "-" && !strings.HasPrefix(item, "- ") {
					break
				}
				raw = append(raw, strings.TrimPrefix(item, "-"))
			}
		default:
			raw = strings.Split(v, ",")
		}
		var tags []string
		seen := make(map[string]bool)
		for _, r := range raw {
			if t := normTag(unquote(strings.TrimSpace(r))); t != "" && !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
		return tags
	}
	return nil
}

// normTag lowercases a tag and drops a leading "#", so that "#Interview"
// and "interview" are the same tag.
func normTag(tag string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(tag), "#"))
}

// hasTag reports whether tags includes want, either exactly or as the parent
// of a nested tag: want "project" is carried by "project/ice".
func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want || strings.HasPrefix(t, want+"/") {
			return true
		}
	}
	return false
}
