package wrkit

import (
	"regexp"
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

// suffix is what follows the name of an album in brackets: " (Remastered)".
var suffix = regexp.MustCompile(`\s*(\([^()]*\)|\[[^\[\]]*\])\s*$`)

// BareAlbum is the name of an album without what follows it in brackets:
// "Fog [Original Soundtrack] (Remastered)" is "Fog". A name that is all in
// brackets stays.
func BareAlbum(album string) string {
	for {
		bare := suffix.ReplaceAllString(album, "")
		if bare == album || strings.TrimSpace(bare) == "" {
			return album
		}
		album = bare
	}
}

// guest is who joins a title: "(feat. Bo)", "[ft. Bo]", or "feat. Bo" up to the
// next bracket or " - "; "next" is that, and stays.
var guest = regexp.MustCompile(`(?i)\s*(\((feat\.?|ft\.|featuring) [^()]*\)|\[(feat\.?|ft\.|featuring) [^\[\]]*\]| (feat\.|ft\.|featuring) [^(\[]*?(?P<next>\s*[(\[]| - |$))`)

// BareTitle is a title without its guests; one that is nothing else stays.
func BareTitle(title string) string {
	bare := guest.ReplaceAllString(title, "${next}")
	if strings.TrimSpace(bare) == "" {
		return title
	}
	return bare
}
