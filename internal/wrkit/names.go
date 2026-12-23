package wrkit

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// TitleKey is what the names of an artist or album that mean the same share:
// case, spaces and punctuation aside, so "AC/DC" is "ac dc". A name of signs
// only, such as "+", is taken as it is.
func TitleKey(name string) string {
	whole := strings.ToLower(norm.NFC.String(strings.TrimSpace(name)))
	bare := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return r
		}
		return -1
	}, whole)
	if bare == "" {
		return whole
	}
	return bare
}
