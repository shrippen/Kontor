//go:build race

package repos_test

// raceSlowdown is how much slower the race detector makes the code; the
// queries here run about 14 times slower.
const raceSlowdown = 14
