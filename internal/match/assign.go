package match

import (
	"fmt"
	"math"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Weights of what speaks for a file being a track; the best assignment
// has the most of it over all files (E-08).
const (
	// forbidden is the cost of a pair something speaks against.
	forbidden = 1e9

	// keepPlace breaks ties for the playing order Order found.
	keepPlace = 1e-3
)

// Assign finds which file is which track: order[i] is the file for track
// i of the release. It weighs number, title (or file name) and length of
// every file against every track and takes the assignment with the most
// in its favour over all files at once. It refuses, with ErrOrder, when
// that assignment pairs a file with a track something speaks against, or
// a pair that nothing settles.
//
//	files:   01 Gulls 5:00   02 The Harbour 1:40   03 Fog 3:30
//	release: 1 Harbour 1:41  2 Fog 3:32           3 Gulls 4:59
//	order:   [1 2 0]
//
// Tracks without tags (the album keeps its own) keep the order given.
func Assign(files []model.Track, release []model.ReleaseTrack) ([]int, error) {
	if len(files) != len(release) {
		return nil, fmt.Errorf("%w: %d files, %d tracks", ErrOrder, len(files), len(release))
	}

	inOrder := numbered(files)
	cost := make([][]float64, len(files))
	for f, file := range files {
		cost[f] = make([]float64, len(release))
		for t := range release {
			cost[f][t] = pairCost(file, release, t, f, inOrder)
		}
	}
	order := cheapest(cost)

	for t, f := range order {
		if release[t].Tags == nil {
			continue
		}
		if why := against(files[f], release, t); why != "" {
			return nil, fmt.Errorf("%w: %s %s", ErrOrder, files[f].Place, why)
		}
		if !settled(files[f], release, t, inOrder) {
			return nil, fmt.Errorf("%w: %s has no track number, and neither title nor length settle it", ErrOrder, files[f].Place)
		}
	}
	return order, nil
}

// pairCost is low when much speaks for file f (at place f) being track t.
func pairCost(file model.Track, release []model.ReleaseTrack, t, f int, inOrder bool) float64 {
	place := keepPlace * math.Abs(float64(f-t))
	if release[t].Tags == nil {
		return place
	}
	if against(file, release, t) != "" {
		return forbidden
	}

	support := likeness(named(file), title(release[t].Tags))
	if sameNumber(file, release[t], inOrder) {
		support++
	}
	if want := release[t].Length; want != 0 && file.Length != 0 {
		support += 1 - float64((file.Length-want).Abs())/float64(maxDrift)
	}
	return 3 - support + place
}

// settled tells whether something marks the file as track t and no other:
// its number, its title, or its length.
func settled(file model.Track, release []model.ReleaseTrack, t int, inOrder bool) bool {
	return sameNumber(file, release[t], inOrder) || onlyTitle(file, release, t) || onlyLength(file, release, t)
}

// sameNumber tells whether the file carries the track's number and the
// numbers of the folder are without gaps of meaning (none missing, none
// twice).
func sameNumber(file model.Track, track model.ReleaseTrack, inOrder bool) bool {
	return inOrder && wrkit.Number(file.Tags, model.TagTrack) == wrkit.Number(track.Tags, model.TagTrack)
}
