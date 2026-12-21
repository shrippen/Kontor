package match

import "math"

// Percent is how a match shows on the page and the command line: cut to
// whole percent, so 94.6 reads 94 and only a sure match reads 95.
func Percent(match float64) int { return int(math.Floor(match)) }

// Sure tells whether a match is high enough to import without asking:
// from whole percent sure on (E-05, the setting "sure").
func Sure(match float64, sure int) bool { return Percent(match) >= sure }
