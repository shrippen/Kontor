package match

import "math"

// cheapest solves the assignment problem (Hungarian method, O(n²m)):
// cost[f][t] is the cost of file f as track t, with no more files than
// tracks; slots[f] is the track of file f, so that the sum of the costs
// is the least of all assignments that give each file its own track.
// 30 files take well under a millisecond.
func cheapest(cost [][]float64) []int {
	n, m := len(cost), 0
	if n > 0 {
		m = len(cost[0])
	}
	// Potentials u (files) and v (tracks), owner[t] the file that holds
	// track t; all 1-based, index 0 is the free start.
	u, v := make([]float64, n+1), make([]float64, m+1)
	owner, way := make([]int, m+1), make([]int, m+1)

	for f := 1; f <= n; f++ {
		owner[0] = f
		low := make([]float64, m+1)
		used := make([]bool, m+1)
		for i := range low {
			low[i] = math.Inf(1)
		}

		// Grow an alternating path from file f until it ends at a free track.
		t0 := 0
		for owner[t0] != 0 {
			used[t0] = true
			f0, delta, t1 := owner[t0], math.Inf(1), 0
			for t := 1; t <= m; t++ {
				if used[t] {
					continue
				}
				if c := cost[f0-1][t-1] - u[f0] - v[t]; c < low[t] {
					low[t], way[t] = c, t0
				}
				if low[t] < delta {
					delta, t1 = low[t], t
				}
			}
			for t := 0; t <= m; t++ {
				if used[t] {
					u[owner[t]] += delta
					v[t] -= delta
					continue
				}
				low[t] -= delta
			}
			t0 = t1
		}

		// Flip the path.
		for t0 != 0 {
			t1 := way[t0]
			owner[t0] = owner[t1]
			t0 = t1
		}
	}

	slots := make([]int, n)
	for t := 1; t <= m; t++ {
		if owner[t] != 0 {
			slots[owner[t]-1] = t - 1
		}
	}
	return slots
}
