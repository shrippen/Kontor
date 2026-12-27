package model

import "slices"

// Ranked returns at most count of what a search found: those the first rank
// takes, then those the next takes, the rest last; each in the order given.
//
//	begins with "fog": "Sea Fog", "Fog" -> "Fog", "Sea Fog"
func Ranked[T any](found []T, count int, ranks ...func(T) bool) []T {
	bins := make([][]T, len(ranks)+1)
	for _, one := range found {
		at := 0
		for at < len(ranks) && !ranks[at](one) {
			at++
		}
		bins[at] = append(bins[at], one)
	}
	out := slices.Concat(bins...)
	return out[:min(count, len(out))]
}
