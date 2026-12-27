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

// Who joins a title: "(feat. Bo)", "[ft. Bo]" or, without brackets, "feat. Bo"
// up to where a GuestEnd says.
const (
	guestInBrackets = `\((feat\.?|ft\.|featuring) [^()]*\)|\[(feat\.?|ft\.|featuring) [^\[\]]*\]`
	guestUnbraced   = ` (feat\.|ft\.|featuring) [^(\[]*?`
)

// GuestEnd says where a guest without brackets ends; what follows stays.
type GuestEnd int

const (
	GuestToDash    GuestEnd = iota // the next bracket or dash
	GuestToBracket                 // the next bracket
)

var (
	guest = regexp.MustCompile(`(?i)\s*(` + guestInBrackets + `)`)
	// What in the brackets of a guest may name a version: a dash (no hyphen, as
	// in "Jay-Z") or brackets within.
	version = regexp.MustCompile(`[–—]| - |.[(\[]`)
	joins   = regexp.MustCompile(`(?i)\b(feat\.?|ft\.|featuring) `)
	guests  = map[GuestEnd]*regexp.Regexp{
		GuestToDash:    regexp.MustCompile(`(?i)\s*(` + guestInBrackets + `|` + guestUnbraced + `(?P<next>\s*[(\[]| [-–—] |$))`),
		GuestToBracket: regexp.MustCompile(`(?i)\s*(` + guestInBrackets + `|` + guestUnbraced + `(?P<next>\s*[(\[]|$))`),
	}
)

// BareTitle is a title without the guests that surely hide nothing: those in
// brackets with no dash or brackets in them. One that is nothing else stays.
func BareTitle(title string) string {
	bare := guest.ReplaceAllStringFunc(title, func(found string) string {
		if version.MatchString(strings.TrimSpace(found)) {
			return found
		}
		return ""
	})
	if strings.TrimSpace(bare) == "" {
		return title
	}
	return bare
}

// GuestKey is TitleKey with each way to write a guest as one: "Fog ft. Bo" and
// "Fog (feat. Bo)" share it.
func GuestKey(title string) string { return TitleKey(joins.ReplaceAllString(title, "feat ")) }

// LooseTitle is a title without any guest. It may lose a version ("Fog feat.
// Bo Remix" is "Fog"), so what is the same only by it is not surely the same.
func LooseTitle(title string, end GuestEnd) string {
	bare := guests[end].ReplaceAllString(title, "${next}")
	if strings.TrimSpace(bare) == "" {
		return title
	}
	return bare
}

// letters are those without accents that Unicode does not take apart, as path
// rules replace them.
var letters = strings.NewReplacer("ø", "o", "Ø", "o", "æ", "a", "Æ", "a", "ß", "ss")

// FoldedKey is TitleKey without accents: "Größe" and "Grosse" share it.
func FoldedKey(name string) string {
	bare := strings.Map(func(r rune) rune {
		// The accents of Latin, Greek and Cyrillic; kana keep their marks.
		if r >= firstAccent && r <= lastAccent {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	return TitleKey(letters.Replace(bare))
}

// The block "Combining Diacritical Marks" of Unicode.
const (
	firstAccent = 0x300
	lastAccent  = 0x36F
)
