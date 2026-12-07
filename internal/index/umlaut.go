package index

import (
	"slices"
	"strings"
)

// umlauts maps each umlaut that fold keeps to the vowel it is written as
// without its dots.
var umlauts = map[rune]rune{'ä': 'a', 'ö': 'o', 'ü': 'u'}

var toUmlaut = map[rune]rune{'a': 'ä', 'o': 'ö', 'u': 'ü'}

// maxSpellings caps how many spellings of one query word are looked up.
const maxSpellings = 64

// spellings returns the ways the folded query word w may be written in the
// notes, w itself first: each umlaut also as the bare vowel and as the vowel
// followed by e (Müller as muller and mueller), and each a, o or u, and each
// ae, oe or ue, also as the umlaut (Mueller and Muller as müller). A plain
// a, o or u is not matched with ae, oe or ue, so poet doesn't find pot, nor
// Muller Mueller. A word with so many vowels that its spellings would pass
// maxSpellings only has its umlauts and ae, oe and ue tried.
func spellings(w string) []string {
	if !strings.ContainsAny(w, "aouäöü") {
		return []string{w}
	}
	rs := []rune(w)
	out := spell(rs, true)
	if len(out) > maxSpellings {
		out = spell(rs, false)
	}
	return out[:min(len(out), maxSpellings)]
}

// spell lists the spellings of rs as spellings describes them, umlauting
// plain vowels only if vowels is set.
func spell(rs []rune, vowels bool) []string {
	out := []string{""}
	seen := map[string]bool{}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		var options []string
		skip := false
		switch {
		case umlauts[r] != 0:
			options = []string{string(r), string(umlauts[r]), string(umlauts[r]) + "e"}
		case r == 'a' || r == 'o' || r == 'u':
			uml := toUmlaut[r]
			options = []string{string(r)}
			if i+1 < len(rs) && rs[i+1] == 'e' {
				// Either "ue" as it is, or ü; both use up the e.
				options = []string{string(r) + "e", string(uml)}
				skip = true
			} else if vowels {
				options = append(options, string(uml))
			}
		default:
			options = []string{string(r)}
		}
		if skip {
			i++
		}
		next := make([]string, 0, len(out)*len(options))
		for _, o := range out {
			for _, opt := range options {
				next = append(next, o+opt)
			}
		}
		out = next
		if len(out) > 4*maxSpellings {
			out = out[:4*maxSpellings]
		}
	}
	unique := out[:0]
	for _, s := range out {
		if !seen[s] {
			seen[s] = true
			unique = append(unique, s)
		}
	}
	return unique
}

// withoutUmlauts returns w with each umlaut written as the bare vowel.
func withoutUmlauts(w string) string {
	if !strings.ContainsAny(w, "äöü") {
		return w
	}
	return strings.Map(func(r rune) rune {
		if v, ok := umlauts[r]; ok {
			return v
		}
		return r
	}, w)
}

// umlautsSpelledOut returns w with each umlaut written as the vowel followed
// by e.
func umlautsSpelledOut(w string) string {
	if !strings.ContainsAny(w, "äöü") {
		return w
	}
	var b strings.Builder
	for _, r := range w {
		if v, ok := umlauts[r]; ok {
			b.WriteRune(v)
			b.WriteByte('e')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// withUmlautsFound adds to the spellings keys of a query word the spellings
// of each one that has umlauts and that has reports to be in the notes, so
// that a word typed with ae, oe or ue finds everything the umlaut finds.
// Schroedinger then also finds Schrodinger, but only if some note has
// Schrödinger: without that, nothing tells that the oe stands for an umlaut,
// and poet would find pot.
func withUmlautsFound(keys []string, has func(string) bool) []string {
	out := slices.Clone(keys)
	for _, k := range keys {
		if !strings.ContainsAny(k, "äöü") || !has(k) {
			continue
		}
		for _, s := range spellings(k) {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}
