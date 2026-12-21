package match

import "math"

// cheapest solves the assignment problem (Hungarian method, O(n³)):
// cost[f][t] is the cost of file f as track t; order[t] is the file of
// track t, so that the sum of the costs is the least of all assignments.
// 30 files take well under a millisecond.
func cheapest(cost [][]float64) []int {
	n := len(cost)
	// Potentials u (tracks) and v (files), owner[f] the track that holds
	// file f; all 1-based, index 0 is the free start.
	u, v := make([]float64, n+1), make([]float64, n+1)
	owner, way := make([]int, n+1), make([]int, n+1)

	for t := 1; t <= n; t++ {
		owner[0] = t
		low := make([]float64, n+1)
		used := make([]bool, n+1)
		for i := range low {
			low[i] = math.Inf(1)
		}

		// Grow an alternating path from track t until it ends at a free file.
		f0 := 0
		for owner[f0] != 0 {
			used[f0] = true
			t0, delta, f1 := owner[f0], math.Inf(1), 0
			for f := 1; f <= n; f++ {
				if used[f] {
					continue
				}
				if c := cost[f-1][t0-1] - u[t0] - v[f]; c < low[f] {
					low[f], way[f] = c, f0
				}
				if low[f] < delta {
					delta, f1 = low[f], f
				}
			}
			for f := 0; f <= n; f++ {
				if used[f] {
					u[owner[f]] += delta
					v[f] -= delta
					continue
				}
				low[f] -= delta
			}
			f0 = f1
		}

		// Flip the path.
		for f0 != 0 {
			f1 := way[f0]
			owner[f0] = owner[f1]
			f0 = f1
		}
	}

	order := make([]int, n)
	for f := 1; f <= n; f++ {
		order[owner[f]-1] = f - 1
	}
	return order
}
