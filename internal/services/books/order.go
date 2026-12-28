package books

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.senan.xyz/natcmp"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// InOrder sorts the files of a book as they are heard: folder by folder, and
// in each by the first that tells all its files apart:
//
//	the number their names begin with   01 Fog.mp3, 02 Sea.mp3
//	disc and track of their tags
//	their names, "2" before "10"        CD1-01.mp3, CD1-02.mp3, CD2-01.mp3
//
// The number goes before the tags: so the owner can set any order by renaming.
func InOrder(tracks []model.Track) {
	slices.SortFunc(tracks, func(a, b model.Track) int {
		return cmp.Or(ByName(path.Dir(a.Place.Rel), path.Dir(b.Place.Rel)), ByName(a.Place.Rel, b.Place.Rel))
	})
	for len(tracks) > 0 {
		folder := path.Dir(tracks[0].Place.Rel)
		end := slices.IndexFunc(tracks, func(t model.Track) bool { return path.Dir(t.Place.Rel) != folder })
		if end < 0 {
			end = len(tracks)
		}
		if !byRank(tracks[:end], nameRank) {
			byRank(tracks[:end], tagRank)
		}
		tracks = tracks[end:]
	}
}

// ByName compares two names as they are counted, "2" before "10".
func ByName(a, b string) int {
	return cmp.Or(natcmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

// placing is the disc and number of a file; false if it has none.
type placing func(model.Track) ([2]int, bool)

// byRank sorts the files if each has a rank of its own, else it leaves them.
func byRank(tracks []model.Track, of placing) bool {
	seen := map[[2]int]bool{}
	for _, track := range tracks {
		at, ok := of(track)
		if !ok || seen[at] {
			return false
		}
		seen[at] = true
	}
	slices.SortFunc(tracks, func(a, b model.Track) int {
		first, _ := of(a)
		second, _ := of(b)
		return slices.Compare(first[:], second[:])
	})
	return true
}

func nameRank(track model.Track) ([2]int, bool) {
	name := path.Base(track.Place.Rel)
	digits := name[:len(name)-len(strings.TrimLeft(name, "0123456789"))]
	number, err := strconv.Atoi(digits)
	return [2]int{0, number}, err == nil
}

func tagRank(track model.Track) ([2]int, bool) {
	number := wrkit.Number(track.Tags, model.TagTrack)
	return [2]int{wrkit.Number(track.Tags, model.TagDisc), number}, number > 0
}
