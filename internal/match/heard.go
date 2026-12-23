package match

import (
	"cmp"
	"maps"
	"slices"

	"kontor/internal/model"
)

// mostHeard is how many releases the sound of a folder proposes at most.
const mostHeard = 5

// Explaining picks the releases that explain most files of a folder by their
// sound, the best first: those most files are known from, among equals the
// more alike in sum, then by ID. e.g. files heard on {A B}, {A}, {A C}
// give A, then B and C by their scores.
func Explaining(files []model.Heard) []string {
	count, score := map[string]int{}, map[string]float64{}
	for _, file := range files {
		for _, release := range file.Releases {
			count[release.ID]++
			score[release.ID] += release.Score
		}
	}

	ids := slices.SortedFunc(maps.Keys(count), func(a, b string) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(score[b], score[a]), cmp.Compare(a, b))
	})
	return ids[:min(len(ids), mostHeard)]
}
