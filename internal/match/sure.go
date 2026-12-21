package match

import "math"

// sureMatch is the match from which an album counts as sure (E-05: the
// default; the setting comes with the import).
const sureMatch = 95

// Percent is how a match shows on the page and the command line: cut to
// whole percent, so 94.6 reads 94 and only a sure match reads 95.
func Percent(match float64) int { return int(math.Floor(match)) }

// Sure tells whether a match is high enough to import without asking.
func Sure(match float64) bool { return Percent(match) >= sureMatch }
