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

// NoFile is the entry of Assign for a track the album lacks.
const NoFile = -1

// Assign finds which file is which track: order[t] is the file for track
// t of the release, or NoFile when the album lacks it. It weighs number,
// title (or file name) and length of every file against every track and
// takes the assignment with the most in its favour over all files at
// once. It refuses, with errOrder, when that assignment pairs a file with
// a track something speaks against, or a pair that nothing settles.
//
//	files:   01 Gulls 5:00   02 The Harbour 1:40   03 Fog 3:30
//	release: 1 Harbour 1:41  2 Fog 3:32           3 Gulls 4:59
//	order:   [1 2 0]
//
// Fewer files than tracks is an album that lacks some (E-09): each file
// still gets its own track, the others are NoFile. Then a number settles
// nothing alone (the folder may be one CD of two, or lack a track in the
// middle), unless the numbers show the gaps (numbersHold).
// More files than tracks is refused.
// Tracks without tags (the album keeps its own) keep the order given.
//
// Where all that does not tell, it tries again with what the sound of the
// files is known as (Track.Recordings), a hint only (E-16).
func Assign(files []model.Track, release []model.ReleaseTrack) ([]int, error) {
	order, err := assign(files, release, make([]heardAs, len(files)))
	if err == nil {
		return order, nil
	}
	known, any := knownBySound(files, release)
	if !any {
		return nil, err
	}
	if order, failed := assign(files, release, known); failed == nil {
		return order, nil
	}
	return nil, err
}

// assign is Assign with what is heard of each file.
func assign(files []model.Track, release []model.ReleaseTrack, known []heardAs) ([]int, error) {
	if len(files) > len(release) {
		return nil, fmt.Errorf("%w: %d files, %d tracks", errOrder, len(files), len(release))
	}

	inOrder := inOrder(files, release)
	cost := make([][]float64, len(files))
	for f, file := range files {
		cost[f] = make([]float64, len(release))
		for t := range release {
			cost[f][t] = pairCost(file, release, t, f, inOrder, known[f])
		}
	}
	slots := cheapest(cost)
	order := make([]int, len(release))
	for t := range order {
		order[t] = NoFile
	}
	for f, t := range slots {
		order[t] = f
	}

	for f, t := range slots {
		if release[t].Tags == nil {
			continue
		}
		if why := against(files[f], release, t); why != "" {
			return nil, fmt.Errorf("%w: %s %s", errOrder, files[f].Place, why)
		}
		if !settled(files[f], release, t, inOrder, known[f]) {
			return nil, fmt.Errorf("%w: nothing settles %s: neither its number nor its title nor its length", errOrder, files[f].Place)
		}
	}
	return order, nil
}

// inOrder says whether the track numbers of the files can be trusted.
func inOrder(files []model.Track, release []model.ReleaseTrack) bool {
	return numbered(files) && (len(files) == len(release) || numbersHold(files, release))
}

// numbersHold tells whether the track numbers of files that lack tracks
// can be trusted. With several CDs every file names its CD. On each CD
// the numbers show where the gaps are (the highest is above the count of
// files) or the CD is whole: files numbered 1..k of more titles may be
// numbered anew. It still guesses: files renumbered and then one lost
// (1-4, 6-10 of 12), or CD 2 tagged as disc 1, are placed wrongly. Such
// an album never imports itself; the owner sees each file in the preview.
func numbersHold(files []model.Track, release []model.ReleaseTrack) bool {
	have, want, high := map[int]int{}, map[int]int{}, map[int]int{}
	for _, track := range release {
		want[wrkit.Number(track.Tags, model.TagDisc)]++
	}
	for _, file := range files {
		disc := wrkit.Number(file.Tags, model.TagDisc)
		if len(want) > 1 && wrkit.Get(file.Tags, model.TagDisc) == "" {
			return false
		}
		have[disc]++
		high[disc] = max(high[disc], wrkit.Number(file.Tags, model.TagTrack))
	}
	for disc, n := range have {
		if n != want[disc] && high[disc] <= n {
			return false
		}
	}
	return true
}

// pairCost is low when much speaks for file f (at place f) being track t.
func pairCost(file model.Track, release []model.ReleaseTrack, t, f int, inOrder bool, known heardAs) float64 {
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
	support += float64(known.of(t))
	return 3 - support + place
}

// settled tells whether something marks the file as track t and no other:
// its number, its title, its length or its recording. A length does not
// settle what the sound places elsewhere.
func settled(file model.Track, release []model.ReleaseTrack, t int, inOrder bool, known heardAs) bool {
	if sameNumber(file, release[t], inOrder) || onlyTitle(file, release, t) || known.only(t) {
		return true
	}
	return known.of(t) != heardElsewhere && onlyLength(file, release, t)
}

// sameNumber tells whether the file carries the track's number and the
// numbers of the folder can be trusted: none missing, none twice, and
// with tracks lacking, the CD named (see numbersHold).
func sameNumber(file model.Track, track model.ReleaseTrack, inOrder bool) bool {
	return inOrder && wrkit.Number(file.Tags, model.TagTrack) == wrkit.Number(track.Tags, model.TagTrack)
}
