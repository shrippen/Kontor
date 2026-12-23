package checks

import (
	"path"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Delivery says what is wrong with a folder a plugin fetched (P-05); nothing
// means it may go into the inbox. expected is the number of tracks, 0 if
// nobody said.
func Delivery(folder model.Folder, damaged []model.Damaged, expected int) []model.Flaw {
	if len(folder.Tracks) == 0 {
		return []model.Flaw{{Kind: model.FlawNone}}
	}

	var out []model.Flaw
	if expected > 0 && len(folder.Tracks) != expected {
		out = append(out, model.Flaw{Kind: model.FlawCount, Number: len(folder.Tracks), Expected: expected})
	}
	for _, file := range damaged {
		out = append(out, model.Flaw{Kind: model.FlawDamaged, File: file.File, Damage: file.What})
	}
	return append(out, trackFlaws(folder)...)
}

// onDisc is a track's number on its CD. Without a disc tag the folder says
// which CD it is: "CD1/01" and "CD2/01" are two.
type onDisc struct {
	dir          string
	disc, number int
}

// trackFlaws finds unreadable and empty files, and a number given twice.
func trackFlaws(folder model.Folder) []model.Flaw {
	var out []model.Flaw
	seen := map[onDisc]bool{}
	for _, track := range folder.Tracks {
		name := strings.TrimPrefix(track.Place.Rel, folder.Place.Rel+"/")
		if track.Problem != "" {
			out = append(out, model.Flaw{Kind: model.FlawUnreadable, File: name})
			continue
		}
		if track.Length <= 0 {
			out = append(out, model.Flaw{Kind: model.FlawEmpty, File: name})
		}

		at := onDisc{disc: wrkit.Number(track.Tags, model.TagDisc), number: wrkit.Number(track.Tags, model.TagTrack)}
		// Number takes a missing disc for the first.
		if wrkit.Get(track.Tags, model.TagDisc) == "" {
			at.dir = path.Dir(name)
		}
		if at.number > 0 && seen[at] {
			out = append(out, model.Flaw{Kind: model.FlawTwice, File: name, Number: at.number})
		}
		seen[at] = true
	}
	return out
}

// SameName says whether two names mean the same: case, spaces and
// punctuation aside, so "AC/DC" is "ac dc". A name of signs only, such as
// "+", is compared as it is.
func SameName(a, b string) bool { return nameKey(a) == nameKey(b) }

func nameKey(name string) string {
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

// Sought is an album to look for in the library.
type Sought struct {
	Artist, Title string
	Tracks        int           // 0: any number
	Quality       model.Quality // "": CD
}

// ranks orders the qualities; a mixed album counts as its worst.
var ranks = map[model.Quality]int{model.QualityMixed: 1, model.QualityLossy: 1, model.QualityLossless: 2, model.QualityHiRes: 3}

// Owned returns the folder of the album of the library that makes fetching
// the sought one needless (P-07): same names, no fewer tracks, no worse.
func Owned(cards []model.Card, sought Sought) (string, bool) {
	need, known := ranks[sought.Quality]
	if !known {
		need = ranks[model.QualityLossless]
	}
	for _, card := range cards {
		if card.Tracks < sought.Tracks || ranks[Quality(card)] < need {
			continue
		}
		if SameName(card.Artist, sought.Artist) && SameName(card.Title, sought.Title) {
			return card.Folder, true
		}
	}
	return "", false
}
