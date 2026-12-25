//go:build !race

package books

// raceShare is how much of the large tests runs: all without the race detector.
const raceShare = 1

// seeds are the cases of a large random test: here all of them.
func seeds(all, _ uint64, _ ...uint64) []uint64 { return upTo(all) }

// failingMinutes is how long TestFailingForDays plays: every minute of three days.
const failingMinutes = 3 * 24 * 60
