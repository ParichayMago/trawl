package index

import "strings"

// stem reduces an English word to a form shared by its plural and its other
// inflected forms, so that glacier and glaciers, drill, drilled and drilling,
// and study and studies all have the same stem. The stem is not always a
// word itself ("studi").
//
// It follows steps 1a, 1b, 1c and the first half of step 5 of the Porter2
// (Snowball English) stemmer, which take off the endings of plurals, past
// tenses and -ing forms. The other steps also take off endings such as -ment,
// -ence and -ization, which make different words look the same (experiment
// and experience would both become "experi"), so they are left out.
//
// Words that are not made only of the letters a to z, or are shorter than
// three letters, are their own stem.
func stem(word string) string {
	if len(word) <= 2 || !isAZ(word) {
		return word
	}
	if s, ok := stemExceptions[word]; ok {
		return s
	}
	w := []byte(word)
	// A y at the start of the word or after a vowel is a consonant, marked
	// as Y until the end.
	for i := range w {
		if w[i] == 'y' && (i == 0 || isVowel(w[i-1])) {
			w[i] = 'Y'
		}
	}
	r1, r2 := regions(w)

	// Step 1a: plurals.
	switch {
	case hasSuffix(w, "sses"):
		w = w[:len(w)-2]
	case hasSuffix(w, "ied"), hasSuffix(w, "ies"):
		if len(w) > 4 {
			w = w[:len(w)-2] // studies -> studi
		} else {
			w = w[:len(w)-1] // ties -> tie
		}
	case hasSuffix(w, "us"), hasSuffix(w, "ss"):
	case hasSuffix(w, "s"):
		if hasVowel(w[:len(w)-2]) {
			w = w[:len(w)-1]
		}
	}
	if stemInvariant[string(w)] {
		return string(w)
	}

	// Step 1b: past tenses and -ing forms.
	switch {
	case hasSuffix(w, "eedly"), hasSuffix(w, "eed"):
		suffix := 3
		if hasSuffix(w, "eedly") {
			suffix = 5
		}
		if len(w)-suffix >= r1 {
			w = append(w[:len(w)-suffix], "ee"...)
		}
	case hasSuffix(w, "ed"), hasSuffix(w, "edly"), hasSuffix(w, "ing"), hasSuffix(w, "ingly"):
		suffix := 0
		for _, s := range []string{"ingly", "edly", "ing", "ed"} {
			if hasSuffix(w, s) {
				suffix = len(s)
				break
			}
		}
		if !hasVowel(w[:len(w)-suffix]) {
			break
		}
		w = w[:len(w)-suffix]
		switch {
		case hasSuffix(w, "at"), hasSuffix(w, "bl"), hasSuffix(w, "iz"):
			w = append(w, 'e') // rated -> rate
		case endsInDouble(w):
			w = w[:len(w)-1] // running -> run
		case r1 >= len(w) && endsInShortSyllable(w):
			w = append(w, 'e') // hoping -> hope
		}
	}

	// Step 1c: a final y after a consonant, as in study and studies.
	if n := len(w); n > 2 && (w[n-1] == 'y' || w[n-1] == 'Y') && !isVowel(w[n-2]) {
		w[n-1] = 'i'
	}

	// Step 5: a final e, as in wish and wishes or house and housing.
	if n := len(w); n > 0 && w[n-1] == 'e' {
		if n-1 >= r2 || n-1 >= r1 && !endsInShortSyllable(w[:n-1]) {
			w = w[:n-1]
		}
	}
	return strings.ToLower(string(w))
}

// stemExceptions holds words the rules would get wrong.
var stemExceptions = map[string]string{
	"skis": "ski", "skies": "sky", "sky": "sky",
	"dying": "die", "lying": "lie", "tying": "tie",
	"news": "news", "howe": "howe", "atlas": "atlas", "cosmos": "cosmos",
	"bias": "bias", "andes": "andes",
}

// stemInvariant holds words that, once step 1a is done, look like they end
// in -ing or -ed but don't.
var stemInvariant = map[string]bool{
	"inning": true, "outing": true, "canning": true, "herring": true,
	"earring": true, "proceed": true, "exceed": true, "succeed": true,
}

// regions returns where Porter2's regions R1 and R2 of w start: R1 after
// the first consonant that follows a vowel, and R2 after the first such
// consonant inside R1. Either may start at len(w), leaving it empty.
func regions(w []byte) (r1, r2 int) {
	afterVowelConsonant := func(from int) int {
		for i := from + 1; i < len(w); i++ {
			if !isVowel(w[i]) && isVowel(w[i-1]) {
				return i + 1
			}
		}
		return len(w)
	}
	r1 = afterVowelConsonant(0)
	for _, p := range []string{"gener", "commun", "arsen"} {
		if strings.HasPrefix(string(w), p) {
			r1 = len(p)
		}
	}
	return r1, afterVowelConsonant(r1)
}

// endsInShortSyllable reports whether w ends in a consonant other than w, x
// or Y after a vowel that itself follows a consonant, or is a vowel followed
// by a consonant and nothing else.
func endsInShortSyllable(w []byte) bool {
	n := len(w)
	if n == 2 {
		return isVowel(w[0]) && !isVowel(w[1])
	}
	return n >= 3 && !isVowel(w[n-3]) && isVowel(w[n-2]) && !isVowel(w[n-1]) &&
		w[n-1] != 'w' && w[n-1] != 'x' && w[n-1] != 'Y'
}

func endsInDouble(w []byte) bool {
	n := len(w)
	return n >= 2 && w[n-1] == w[n-2] && strings.IndexByte("bdfgmnprt", w[n-1]) >= 0
}

func isVowel(c byte) bool { return strings.IndexByte("aeiouy", c) >= 0 }

func hasVowel(w []byte) bool {
	for _, c := range w {
		if isVowel(c) {
			return true
		}
	}
	return false
}

func hasSuffix(w []byte, s string) bool { return strings.HasSuffix(string(w), s) }

func isAZ(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
}
