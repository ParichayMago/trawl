package index

import (
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// literalKey is the key a word is looked up by in a literal search: the word
// as written, only lowercased, with its accents composed the usual way so
// that an ö pasted from a PDF as o and a combining diaeresis is still ö.
func literalKey(word string) string {
	return norm.NFC.String(strings.ToLower(word))
}

// literalTokenize is tokenize with literal keys.
func literalTokenize(text string) (tokens, also []string) {
	rs := []rune(text)
	for _, span := range tokenSpans(rs) {
		word := rs[span[0]:span[1]]
		a := ""
		if bare := withoutFootnoteMark(word); bare != nil {
			a = literalKey(string(bare))
		}
		tokens = append(tokens, literalKey(string(word)))
		also = append(also, a)
	}
	return tokens, also
}

// literalWords returns postings by literal key for the notes that may
// contain the words of query as written, in their text or, if titles is
// set, in their titles. The index holds folded words only, so it finds the
// notes that contain a word in some spelling, and literalWords reads them
// again to see how they spell it.
func (idx *Index) literalWords(query string, titles bool) map[string]*Postings {
	src := idx.Words
	if titles {
		src = idx.TitleWords
	}
	seen := make(map[int32]bool)
	addDocs := func(ps *Postings) {
		for _, doc := range ps.Docs {
			seen[doc] = true
		}
	}
	for _, t := range parseQueryWith(query, literalKey) {
		for _, w := range t.words {
			prefix, isPrefix := strings.CutSuffix(w, "*")
			if !isPrefix {
				if ps := src[fold(w)]; ps != nil {
					addDocs(ps)
				}
				continue
			}
			p := fold(prefix)
			for k, ps := range src {
				if strings.HasPrefix(k, p) {
					addDocs(ps)
				}
			}
		}
	}
	docs := make([]int32, 0, len(seen))
	for doc := range seen {
		docs = append(docs, doc)
	}
	slices.Sort(docs)

	out := make(map[string]*Postings)
	for _, id := range docs {
		d := idx.Docs[id]
		if !idx.online(d) {
			continue
		}
		text, err := readNote(idx.Path(d))
		if err != nil {
			continue
		}
		if titles {
			text = titleText(d.Path, text)
		}
		tokens, also := literalTokenize(text)
		addPostings(out, id, tokens, also)
	}
	return out
}
