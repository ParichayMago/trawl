package index

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Correction is a query word that no note contains, and the word that
// Correct put in its place.
type Correction struct {
	From, To string
}

// Correct replaces each word of query that no note contains, in any of its
// forms, with the closest word that notes do contain, and returns the new
// query along with what it replaced; if it replaced nothing, it returns query
// as it was. With titles set it looks only at the words in titles, but leaves
// alone a word that is in some note's text.
//
// Closest means the fewest letters added, removed, changed or swapped with
// the next one, at most one for words of three to five letters and two for
// longer ones, taking an umlaut for its bare vowel or for the vowel followed
// by e. Shorter words, words with digits and words ending in "*" are left
// alone. Among equally close words the one in the most notes wins.
func (idx *Index) Correct(query string, titles bool) (string, []Correction) {
	words := idx.Words
	if titles {
		words = idx.TitleWords
	}
	terms := parseQuery(query)
	var fixes []Correction
	fixed := make(map[string]string)
	for ti, t := range terms {
		for wi, w := range t.words {
			to, ok := fixed[w]
			if !ok {
				if len(expand(words, w, false)) > 0 || titles && len(expand(idx.Words, w, false)) > 0 {
					continue
				}
				if to = closest(words, w); to == "" {
					continue
				}
				fixed[w] = to
				fixes = append(fixes, Correction{w, to})
			}
			terms[ti].words[wi] = to
		}
	}
	if len(fixes) == 0 {
		return query, nil
	}
	parts := make([]string, len(terms))
	for i, t := range terms {
		s := strings.Join(t.words, " ")
		if len(t.words) > 1 {
			s = `"` + s + `"`
		}
		switch {
		case t.excluded:
			s = "-" + s
		case t.required && len(t.words) == 1:
			s = "+" + s
		}
		parts[i] = s
	}
	return strings.Join(parts, " "), fixes
}

// closest returns the word in words closest to w, as Correct describes, or
// "" if none is close enough.
func closest(words map[string]*Postings, w string) string {
	if strings.HasSuffix(w, "*") || strings.IndexFunc(w, unicode.IsDigit) >= 0 {
		return ""
	}
	// An umlaut counts as the same letter as its bare vowel, as in search.
	q := []rune(withoutUmlauts(w))
	limit := 0
	switch {
	case len(q) > 5:
		limit = 2
	case len(q) >= 3:
		limit = 1
	}
	if limit == 0 {
		return ""
	}
	type candidate struct {
		word  string
		edits int
		notes int
	}
	var found []candidate
	for v, ps := range words {
		if abs(utf8.RuneCountInString(v)-len(q)) > limit || strings.IndexFunc(v, unicode.IsDigit) >= 0 {
			continue
		}
		d := editDistance(q, []rune(withoutUmlauts(v)), limit)
		if spelled := umlautsSpelledOut(v); spelled != v {
			d = min(d, editDistance(q, []rune(spelled), limit))
		}
		if d <= limit {
			found = append(found, candidate{v, d, len(ps.Docs)})
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.edits != b.edits {
			return a.edits < b.edits
		}
		if a.notes != b.notes {
			return a.notes > b.notes
		}
		return a.word < b.word
	})
	return found[0].word
}

// editDistance returns how many runes must be inserted, deleted, replaced or
// swapped with their neighbour to turn a into b, or, if that is more than
// limit, some number above limit.
func editDistance(a, b []rune, limit int) int {
	// prev2, prev and cur are three consecutive rows of the usual table.
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	prevBest := 0
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		best := cur[0]
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
			best = min(best, cur[j])
		}
		// Every later row is built from this one and the one before.
		if best > limit && prevBest > limit {
			return limit + 1
		}
		prevBest = best
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
