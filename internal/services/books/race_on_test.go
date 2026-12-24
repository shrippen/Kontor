//go:build race

package books

// raceShare is how much of the large tests runs: a fourth, as the race detector makes
// them many times slower, and all tests of a package have ten minutes.
const raceShare = 4
