package index

import "strings"

// term is one thing a query looks for: a single word, or a phrase of words
// that must appear one right after the other.
type term struct {
	words []string
	// required is set for quoted terms: a note must contain every one of them.
	required bool
}

// parseQuery splits a query into its different terms, in the order they
// first appear. Text in double quotes is a phrase that every result must
// contain; a quote left open runs to the end of the query. Everything else
// is loose words, of which a result needs only one.
func parseQuery(q string) []term {
	var terms []term
	at := make(map[string]int)
	add := func(words []string, required bool) {
		if len(words) == 0 {
			return
		}
		key := strings.Join(words, " ")
		if i, ok := at[key]; ok {
			terms[i].required = terms[i].required || required
			return
		}
		at[key] = len(terms)
		terms = append(terms, term{words: words, required: required})
	}
	for i, part := range strings.Split(q, `"`) {
		if i%2 == 1 {
			add(Tokenize(part), true)
			continue
		}
		for _, w := range Tokenize(part) {
			add([]string{w}, false)
		}
	}
	return terms
}
