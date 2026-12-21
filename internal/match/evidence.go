// Package match assigns the files of a folder to the tracks of a release
// and says how sure that is. It is pure: no disk, no network, no clock.
package match

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// errOrder means it is not safe to say which file is which track.
var errOrder = errors.New("cannot tell which file is which track")

const (
	// maxDrift is how far the length of a file may be from the release.
	// Editions differ by a few seconds.
	maxDrift = 7 * time.Second

	// likeTitle is how alike two titles must be to mean the same track:
	// "The Harbour" and "Harbour" are, "Harbour" and "Open Sea" are not.
	likeTitle = 0.7
)

// against says what speaks against the file being track i, or "".
func against(track model.Track, release []model.ReleaseTrack, i int) string {
	want := release[i]
	if want.Length != 0 && !near(track.Length, want.Length) {
		return fmt.Sprintf("lasts %s, track %d of the release %s", track.Length.Round(time.Second), i+1, want.Length.Round(time.Second))
	}

	for _, name := range []string{model.TagDisc, model.TagTrack} {
		// Without a tag, Number assumes disc 1.
		if wrkit.Get(track.Tags, name) == "" {
			continue
		}
		is, should := wrkit.Number(track.Tags, name), wrkit.Number(want.Tags, name)
		if is != 0 && should != 0 && is != should {
			return fmt.Sprintf("has %s %d, the release %d", name, is, should)
		}
	}

	// Only a title tag speaks against a track; a file name often starts
	// with the album, which may be a title too ("Open Sea - 02 - Fog").
	own := likeness(title(track.Tags), title(want.Tags))
	for j, other := range release {
		if like := likeness(title(track.Tags), title(other.Tags)); like >= likeTitle && like > own {
			return fmt.Sprintf("is called %q like track %d of the release, not track %d", title(track.Tags), j+1, i+1)
		}
	}
	return ""
}

// onlyTitle tells whether the title belongs to track i and to no other.
func onlyTitle(track model.Track, release []model.ReleaseTrack, i int) bool {
	own := likeness(named(track), title(release[i].Tags))
	if own < likeTitle {
		return false
	}
	for j, other := range release {
		if j != i && likeness(named(track), title(other.Tags)) >= own {
			return false
		}
	}
	return true
}

// onlyLength tells whether the length belongs to track i and to no other.
func onlyLength(track model.Track, release []model.ReleaseTrack, i int) bool {
	for j, other := range release {
		if j != i && near(track.Length, other.Length) {
			return false
		}
	}
	return release[i].Length != 0
}

func near(a, b time.Duration) bool { return (a - b).Abs() <= maxDrift }

func title(tags model.Tags) string { return wrkit.Get(tags, model.TagTitle) }

// named is a file's title, or its name without folder and extension when
// it has none: "CD1/03 - Fog.flac" is "03 - Fog".
func named(track model.Track) string {
	if t := title(track.Tags); t != "" {
		return t
	}
	base := path.Base(track.Place.Rel)
	return strings.TrimSuffix(base, path.Ext(base))
}

// likeness compares two titles: 1 is the same, 0 has nothing in common. Case
// and punctuation do not count.
//
// Files often carry more than the title, "Harbour (2011 Remaster)" or "Duo -
// Harbour". So a title that is whole inside the other counts at least as
// likeTitle, and the more of the other it fills, the more.
func likeness(a, b string) float64 {
	left, right := words(a), words(b)
	short, long := strings.Join(left, " "), strings.Join(right, " ")
	if len(short) > len(long) {
		short, long = long, short
	}
	if short == "" {
		return 0
	}
	if strings.Contains(" "+long+" ", " "+short+" ") {
		return likeTitle + (1-likeTitle)*float64(len(short))/float64(len(long))
	}
	return likePairs(strings.Join(left, ""), strings.Join(right, ""))
}

// words are the runs of letters and digits, in lower case.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
}

// likePairs counts the pairs of letters both texts have, for other
// spellings: "Open Sea" and "Opensea".
func likePairs(a, b string) float64 {
	if a == b {
		return 1
	}
	left, right := pairs(a), pairs(b)
	count := map[[2]rune]int{}
	for _, pair := range left {
		count[pair]++
	}
	common := 0
	for _, pair := range right {
		if count[pair] > 0 {
			count[pair]--
			common++
		}
	}
	return 2 * float64(common) / float64(max(len(left)+len(right), 1))
}

func pairs(text string) (out [][2]rune) {
	runes := []rune(text)
	for i := 1; i < len(runes); i++ {
		out = append(out, [2]rune{runes[i-1], runes[i]})
	}
	return out
}
