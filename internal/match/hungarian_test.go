package match

import (
	"math/rand"
	"testing"
)

// cheapest of random matrices (files <= tracks, equal costs and forbidden
// pairs included) is the least sum of all assignments, each file with a
// track of its own.
func TestCheapest(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for range 2000 {
		files := rng.Intn(5) + 1
		tracks := files + rng.Intn(3)
		cost := make([][]float64, files)
		for f := range cost {
			cost[f] = make([]float64, tracks)
			for t := range cost[f] {
				cost[f][t] = float64(rng.Intn(4))
				if rng.Intn(8) == 0 {
					cost[f][t] = forbidden
				}
			}
		}

		slots := cheapest(cost)
		taken, sum := map[int]bool{}, 0.0
		for f, tr := range slots {
			if taken[tr] {
				t.Fatalf("track %d twice in %v for %v", tr, slots, cost)
			}
			taken[tr] = true
			sum += cost[f][tr]
		}
		if want := leastSum(cost, 0, map[int]bool{}); sum != want {
			t.Fatalf("sum %v, want %v for %v (%v)", sum, want, cost, slots)
		}
	}
}

// leastSum tries every assignment of the files from f on.
func leastSum(cost [][]float64, f int, taken map[int]bool) float64 {
	if f == len(cost) {
		return 0
	}
	best := -1.0
	for tr := range cost[f] {
		if taken[tr] {
			continue
		}
		taken[tr] = true
		sum := cost[f][tr] + leastSum(cost, f+1, taken)
		taken[tr] = false
		if best < 0 || sum < best {
			best = sum
		}
	}
	return best
}
