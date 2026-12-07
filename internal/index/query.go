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
// -e-mail, counts as a phrase. Everything else is loose words, of which a
// result needs only one.
func parseQuery(q string) []term {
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
			add(Tokenize(string(rs[i+1:end])), sign != '-', sign == '-')
			i = end + 1
			continue
		}
		end := i
		for end < len(rs) && rs[end] != '"' && !unicode.IsSpace(rs[end]) {
			end++
		}
		words := Tokenize(string(rs[i:end]))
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
