//go:build !race

package books

// raceShare is how much of the large tests runs: all without the race detector.
const raceShare = 1
