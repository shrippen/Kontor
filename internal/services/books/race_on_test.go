//go:build race

package books

// raceShare is how much of the large tests runs: a sixth, as the race detector makes
// them many times slower, and all tests of a package have ten minutes.
const raceShare = 6

// seeds are the cases of a large random test: with the race detector the first few, and
// those that show what is rare.
func seeds(_, few uint64, rare ...uint64) []uint64 {
	return append(upTo(few), rare...)
}

// failingMinutes is how long TestFailingForDays plays: a sample of two hours.
const failingMinutes = 2 * 60
