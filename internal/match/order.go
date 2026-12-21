package match

import (
	"cmp"
	"slices"

	"go.senan.xyz/natcmp"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Order puts the files in playing order: by their numbers, or by name if
// those are missing or there twice ("2" comes before "10").
func Order(tracks []model.Track) {
	if !numbered(tracks) {
		slices.SortFunc(tracks, func(a, b model.Track) int { return natcmp.Compare(a.Place.Rel, b.Place.Rel) })
		return
	}
	slices.SortFunc(tracks, func(a, b model.Track) int {
		return cmp.Or(
			cmp.Compare(wrkit.Number(a.Tags, model.TagDisc), wrkit.Number(b.Tags, model.TagDisc)),
			cmp.Compare(wrkit.Number(a.Tags, model.TagTrack), wrkit.Number(b.Tags, model.TagTrack)),
		)
	})
}

// numbered tells whether disc and track numbers put the files in order.
func numbered(tracks []model.Track) bool {
	seen := map[[2]int]bool{}
	for _, track := range tracks {
		number := [2]int{wrkit.Number(track.Tags, model.TagDisc), wrkit.Number(track.Tags, model.TagTrack)}
		if number[1] == 0 || seen[number] {
			return false
		}
		seen[number] = true
	}
	return true
}
