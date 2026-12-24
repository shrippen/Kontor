package wrkit

import (
	"regexp"
	"strings"
)

// Pieces of a disc mark: the word for a disc, its number (up to two
// digits, so a year stays; words and roman numerals after a space, so
// "Discone" stays) and a bracketed group that may follow.
const (
	discWord   = `(?:disc|disk|cd)`
	discNumber = `(?:[\s.]*\d{1,2}\b|[\s.]+(?:one|two|three|four|five|six|seven|eight|nine|ten|i|ii|iii|iv|v|vi|vii|viii|ix|x)\b)`
	discMore   = `(?:\s+of\s+\d{1,2}|\s*/\s*\d{1,2}|\s*[:\-–—,][^)\]]*)?`
	bracketed  = `\s*[(\[][^)\]]*[)\]]`
)

// discSuffix is a disc mark at the end of an album name, e.g. "X (Disc 1)",
// "X [CD 2]", "X (Disc 1 of 2)", "X (Disc 1: Early)", "X (Bonus Disc)",
// "X (Disc 1) [Remastered]", "X - Disc 3", "X CD1", "X Disc One".
var discSuffix = regexp.MustCompile(`(?i)(?:` +
	`\s*[(\[]\s*(?:bonus\s+)?` + discWord + `(?:` + discNumber + `|\s+[a-d]\b)?` + discMore + `\s*[)\]](?:` + bracketed + `)*` +
	`|(?:\s*[-–—:,]\s*|\s+)` + discWord + discNumber + `(?:\s+of\s+\d{1,2})?` +
	`)$`)

// discFolder is a folder that is a disc by its whole name: "CD1", "Disc Two",
// "CD2 - Live", "Bonus".
var discFolder = regexp.MustCompile(`(?i)^[(\[]?(?:bonus|` + discWord + `(?:` + discNumber + `|\s+[a-d]\b))(?:$|[\s)\]\-–—:,])`)

// discForms are ways to write a number in the name of a folder, as "CD_1".
var discForms = strings.NewReplacer("_", " ", "cd-", "cd ", "disc-", "disc ", "disk-", "disk ")

// CutDisc is an album name with inner spaces joined and no disc mark; a name that is
// nothing else stays.
func CutDisc(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if plain := discSuffix.ReplaceAllString(name, ""); plain != "" {
		return plain
	}
	return name
}

// FolderAlbum is the name of the album of a folder in lower case and without its disc:
// "fog" for "Fog (Disc 2)" and "Fog_CD2"; "" for "CD2 - Live".
func FolderAlbum(name string) string {
	name = discForms.Replace(strings.ToLower(name))
	if discFolder.MatchString(name) {
		return ""
	}
	return CutDisc(name)
}
