package index

import (
	"strings"
	"unicode"
)

// term is one thing a query looks for or rules out: a single word, or a
// phrase of words that must appear one right after the other.
type term struct {
	words []string
	// required is set for quoted and +terms: a note must contain every one.
	required bool
	// excluded is set for -terms: a note must contain none of them.
	excluded bool
}

// parseQuery splits a query into its different terms, in the order they
// first appear. Text in double quotes is a phrase that every result must
// contain; a quote left open runs to the end of the query. A word or quoted
// phrase written right after "+" must be in every result, and one right after
// "-" must be in none; a signed word that tokenizes into several, such as
// -e-mail, counts as a phrase. A word ending in "*" matches every word that
// starts with it, and is kept with the "*" on. Everything else is loose words,
// of which a result needs only one.
func parseQuery(q string) []term {
	return parseQueryWith(q, fold)
}

// parseQueryWith is parseQuery, turning each word into the key it is looked
// up by with key, such as fold or literalKey.
func parseQueryWith(q string, key func(string) string) []term {
	var terms []term
	at := make(map[string]int)
	add := func(words []string, required, excluded bool) {
		if len(words) == 0 {
			return
		}
		key := strings.Join(words, " ")
		if excluded {
			key = "-" + key
		}
		if i, ok := at[key]; ok {
			terms[i].required = terms[i].required || required
			return
		}
		at[key] = len(terms)
		terms = append(terms, term{words: words, required: required, excluded: excluded})
	}

	rs := []rune(q)
	for i := 0; i < len(rs); {
		if unicode.IsSpace(rs[i]) {
			i++
			continue
		}
		sign := rune(0)
		if (rs[i] == '+' || rs[i] == '-') && i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) {
			sign = rs[i]
			i++
		}
		if rs[i] == '"' {
			end := i + 1
			for end < len(rs) && rs[end] != '"' {
				end++
			}
			add(queryTokens(rs[i+1:end], key), sign != '-', sign == '-')
			i = end + 1
			continue
		}
		end := i
		for end < len(rs) && rs[end] != '"' && !unicode.IsSpace(rs[end]) {
			end++
		}
		words := queryTokens(rs[i:end], key)
		if sign != 0 {
			add(words, sign == '+', sign == '-')
		} else {
			for _, w := range words {
				add([]string{w}, false, false)
			}
		}
		i = end
	}
	return terms
}

// Searchable reports whether query looks for at least one word or phrase,
// rather than only ruling some out.
func Searchable(query string) bool {
	for _, t := range parseQuery(query) {
		if !t.excluded {
			return true
		}
	}
	return false
}

// queryTokens splits text the way Tokenize does, turning each token into a
// key with key, except that a token written with "*" right after it keeps a
// trailing "*" to mark it as a prefix.
func queryTokens(text []rune, key func(string) string) []string {
	var words []string
	for _, span := range tokenSpans(text) {
		w := key(string(text[span[0]:span[1]]))
		if span[1] < len(text) && text[span[1]] == '*' {
			w += "*"
		}
		words = append(words, w)
	}
	return words
}

// queryWord is a query word prepared for matching tokens one by one, the
// way expand matches indexed words.
type queryWord struct {
	keys   []string // its spellings
	stems  []string // the stems of those that have other forms
	prefix bool     // whether the keys are prefixes
}

// newQueryWord prepares w, using has, if it isn't nil, to tell which words
// are indexed. If literal is set, w matches only itself.
func newQueryWord(w string, has func(string) bool, literal bool) queryWord {
	var q queryWord
	w, q.prefix = strings.CutSuffix(w, "*")
	if literal {
		q.keys = []string{w}
		return q
	}
	q.keys = spellings(w)
	if !q.prefix && has != nil {
		q.keys = withUmlautsFound(q.keys, has)
	}
	if !q.prefix {
		for _, k := range q.keys {
			if hasForms(k) {
				q.stems = append(q.stems, stem(k))
			}
		}
	}
	return q
}

// match reports whether the token tok, whose stem is tokStem, matches q, and
// whether it does as typed: a token matches as typed if it is a spelling of
// q or, for a prefix, starts with one, and it also matches if it is another
// form of a spelling.
func (q queryWord) match(tok, tokStem string) (match, asTyped bool) {
	for _, k := range q.keys {
		if tok == k || q.prefix && strings.HasPrefix(tok, k) {
			return true, true
		}
	}
	for _, s := range q.stems {
		if tokStem == s {
			return true, false
		}
	}
	return false, false
}

// hasForms reports whether search looks for the other forms of the query
// word w as well, which it does for English words.
func hasForms(w string) bool {
	return len(w) >= 2 && isAZ(w)
}
