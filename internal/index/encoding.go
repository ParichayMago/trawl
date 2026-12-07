package index

import (
	"bytes"
	"os"
	"strings"
	"unicode/utf8"
)

// readNote reads the note at path and returns its text as UTF-8.
func readNote(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return decode(data), nil
}

// decode turns the bytes of a note into text. Valid UTF-8 is used as is,
// minus any byte order mark. Anything else is taken to be Windows-1252, the
// Latin-1 superset that older editors wrote: an arbitrary Latin-1 file is
// almost never valid UTF-8, while plain ASCII reads the same either way.
func decode(data []byte) string {
	if utf8.Valid(data) {
		return string(bytes.TrimPrefix(data, []byte("\uFEFF")))
	}
	var sb strings.Builder
	sb.Grow(len(data) + len(data)/8)
	for _, c := range data {
		if c >= 0x80 && c <= 0x9F {
			sb.WriteRune(cp1252[c-0x80])
		} else {
			// Latin-1 bytes are the first 256 Unicode code points.
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

// cp1252 maps bytes 0x80–0x9F, where Windows-1252 differs from Latin-1.
// The five bytes Windows-1252 leaves undefined keep their Latin-1 meaning.
var cp1252 = [32]rune{
	'€', '\u0081', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\u008D', 'Ž', '\u008F',
	'\u0090', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\u009D', 'ž', 'Ÿ',
}
