package index

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// fold reduces a word to the form that is indexed and searched for, so that
// spellings people treat as the same word match: it lowercases, takes accents
// off ("Besançon" becomes "besancon"), splits ligatures ("ﬁ"), turns
// full-width letters into ordinary ones, and spells out letters such as ß, æ
// and ø the way they are written without them. The umlauts ä, ö and ü stay,
// so that search can also match them written as ae, oe and ue (see
// spellings), in whichever way they were written: as one character or, as in
// text pasted from a PDF, as a, o or u followed by a combining diaeresis.
//
// Only the general-purpose accents are taken off. The vowel signs and other
// marks of scripts such as Devanagari or Thai stay, since without them
// different words would look the same.
func fold(word string) string {
	if isASCII(word) {
		return strings.ToLower(word)
	}
	var b strings.Builder
	base := rune(0) // the last letter written
	for _, r := range norm.NFKD.String(word) {
		if r == '\u0308' && (base == 'a' || base == 'o' || base == 'u') {
			b.WriteRune(r)
			base = 0
			continue
		}
		if isAccent(r) {
			continue
		}
		r = unicode.ToLower(r)
		base = r
		if s, ok := spelledOut[r]; ok {
			b.WriteString(s)
		} else {
			b.WriteRune(r)
		}
	}
	// Put back together what decomposing split but didn't remove, such as a
	// Korean syllable, so the index keeps words in their usual form.
	return norm.NFC.String(b.String())
}

// spelledOut holds the letters that are not an accented form of another
// letter, and so keep their look after decomposing, but are commonly written
// as these letters when typing without them.
var spelledOut = map[rune]string{
	'ß': "ss",
	'æ': "ae",
	'œ': "oe",
	'ø': "o",
	'đ': "d",
	'ð': "d",
	'ħ': "h",
	'ı': "i",
	'ł': "l",
	'·': "", // ŀ, as in Catalan "coŀlecció", decomposes to l·
	'þ': "th",
}

// isAccent reports whether r is one of the combining marks that put accents
// on letters in general, rather than belonging to a single script.
func isAccent(r rune) bool {
	return r >= 0x0300 && r <= 0x036F || // Combining Diacritical Marks
		r >= 0x1AB0 && r <= 0x1AFF || // Combining Diacritical Marks Extended
		r >= 0x1DC0 && r <= 0x1DFF || // Combining Diacritical Marks Supplement
		r >= 0x20D0 && r <= 0x20FF || // Combining Diacritical Marks for Symbols
		r >= 0xFE20 && r <= 0xFE2F // Combining Half Marks
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
