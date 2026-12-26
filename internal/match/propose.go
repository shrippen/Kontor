package match

import (
	"math"

	"kontor/internal/model"
)

// spare is the cost of a file without a track of its own, when a folder has
// more files than the release: above any pair nothing speaks against.
const spare = 100

// Propose says which track each file is, where that is certain: out[f] is the
// track of file f, or NoFile where something speaks against the best one or
// nothing settles it. It takes what Assign weighs, the sound too, but
// refuses no folder, also not one with more files than tracks.
func Propose(files []model.Track, release []model.ReleaseTrack) []int {
	known := make([]heardAs, len(files))
	if _, err := assign(files, release, known); err != nil { // the sound only where the rest leaves it open
		known, _ = knownBySound(files, release)
	}
	inOrder := inOrder(files, release)

	cost := make([][]float64, len(files))
	for f, file := range files {
		cost[f] = make([]float64, max(len(release), len(files)))
		for t := range cost[f] {
			cost[f][t] = spare
			if t < len(release) {
				cost[f][t] = math.Min(forbidden, pairCost(file, release, t, f, inOrder, known[f]))
			}
		}
	}

	out := cheapest(cost)
	for f, t := range out {
		if t >= len(release) || release[t].Tags == nil || against(files[f], release, t) != "" || !settled(files[f], release, t, inOrder, known[f]) {
			out[f] = NoFile
		}
	}
	return out
}
