package inbox

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"go.senan.xyz/natcmp"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/wrkit"
)

// ErrOrder means it is not safe to say which file is which track.
var ErrOrder = errors.New("cannot tell which file is which track")

const (
	// maxDrift is how far the length of a file may be from the release.
	// Editions differ by a few seconds.
	maxDrift = 7 * time.Second

	// likeTitle is how alike two titles must be to mean the same track:
	// "The Harbour" and "Harbour" are, "Harbour" and "Open Sea" are not.
	likeTitle = 0.7

	// clearly is how much more alike a title unlike both must be to speak
	// against a place: "Open Sea (2011 Remaster)" is not "Open Sea (live)",
	// but far more that than "Harbour (live)".
	clearly = 0.4
)

// sortTracks puts the files in playing order: by their numbers, or by name
// if those are missing or there twice ("2" comes before "10").
func sortTracks(tracks []model.Track) {
	if !numbered(tracks) {
		slices.SortFunc(tracks, func(a, b model.Track) int { return natcmp.Compare(a.Place.Rel, b.Place.Rel) })
		return
	}
	slices.SortFunc(tracks, func(a, b model.Track) int {
		return cmp.Or(
			cmp.Compare(paths.Number(a.Tags, model.TagDisc), paths.Number(b.Tags, model.TagDisc)),
			cmp.Compare(paths.Number(a.Tags, model.TagTrack), paths.Number(b.Tags, model.TagTrack)),
		)
	})
}

// numbered tells whether disc and track numbers put the files in order.
func numbered(tracks []model.Track) bool {
	seen := map[[2]int]bool{}
	for _, track := range tracks {
		number := [2]int{paths.Number(track.Tags, model.TagDisc), paths.Number(track.Tags, model.TagTrack)}
		if number[1] == 0 || seen[number] {
			return false
		}
		seen[number] = true
	}
	return true
}

// checkOrder makes sure that no track gets the tags of another. Nothing the
// file says may speak against its place: length, numbers, title. And one
// thing must speak for it.
func checkOrder(tracks []model.Track, release []model.ReleaseTrack) error {
	inOrder := numbered(tracks)
	for i, track := range tracks {
		if release[i].Tags == nil {
			continue // the file keeps its own tags
		}
		if why := against(track, release, i); why != "" {
			return fmt.Errorf("%w: %s %s", ErrOrder, track.Place, why)
		}
		if !inOrder && !onlyTitle(track, release, i) && !onlyLength(track, release, i) {
			return fmt.Errorf("%w: %s has no track number, and neither title nor length settle it", ErrOrder, track.Place)
		}
	}
	return nil
}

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
		is, should := paths.Number(track.Tags, name), paths.Number(want.Tags, name)
		if is != 0 && should != 0 && is != should {
			return fmt.Sprintf("has %s %d, the release %d", name, is, should)
		}
	}

	own := likeness(title(track.Tags), title(want.Tags))
	for j, other := range release {
		if like := likeness(title(track.Tags), title(other.Tags)); (like >= likeTitle && like > own) || like > own+clearly {
			return fmt.Sprintf("is called %q like track %d of the release, not track %d", title(track.Tags), j+1, i+1)
		}
	}
	return ""
}

// onlyTitle tells whether the title belongs to track i and to no other.
func onlyTitle(track model.Track, release []model.ReleaseTrack, i int) bool {
	own := likeness(title(track.Tags), title(release[i].Tags))
	if own < likeTitle {
		return false
	}
	for j, other := range release {
		if j != i && likeness(title(track.Tags), title(other.Tags)) >= own {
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

// likeness compares two titles: 1 is the same, 0 has nothing in common. Case
// and punctuation do not count.
//
// Files often carry more than the title, "Harbour (2011 Remaster)" or "Duo -
// Harbour". So a title whose words are all in the other counts at least as
// likeTitle, and the more of the other it fills, the more: "Harbour [1994
// Demo]" is more "Harbour (demo)" than "Harbour". A word may be cut short,
// "Instr." for "Instrumental".
func likeness(a, b string) float64 {
	left, right := words(a), words(b)
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	inLeft, inRight := within(right, left), within(left, right)
	switch {
	case inLeft && inRight:
		return 1
	case inLeft:
		return likeTitle + (1-likeTitle)*float64(letterCount(right))/float64(letterCount(left))
	case inRight:
		return likeTitle + (1-likeTitle)*float64(letterCount(left))/float64(letterCount(right))
	}
	return likePairs(strings.Join(left, ""), strings.Join(right, ""))
}

// shortest is the length from which a word may stand for a longer one.
const shortest = 3

// within tells whether every word of some is in all, maybe cut short.
func within(some, all []string) bool {
	for _, word := range some {
		found := slices.ContainsFunc(all, func(other string) bool {
			short, long := word, other
			if len(short) > len(long) {
				short, long = long, short
			}
			return word == other || (len(short) >= shortest && strings.HasPrefix(long, short))
		})
		if !found {
			return false
		}
	}
	return true
}

func letterCount(words []string) (n int) {
	for _, word := range words {
		n += len([]rune(word))
	}
	return n
}

// credit is a bracket that names where a track is from or who joins in:
// "(From Night Ferry)", "[feat. Al]". It says nothing about the track.
var credit = regexp.MustCompile(`(?i)[(\[]\s*(from|feat\.?|ft\.?|featuring|with|aus)\s[^)\]]*[)\]]`)

// words are the runs of letters and digits, in lower case.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(credit.ReplaceAllString(text, " ")), func(r rune) bool {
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
