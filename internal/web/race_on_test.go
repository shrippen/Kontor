//go:build race

package web_test

import "testing"

// raceSlowdown is how much slower the race detector makes the code; Go
// names 2 to 20 times, the pages here run about 4 times slower.
const raceSlowdown = 10

// skipRaced leaves a test of speed to the CI step "Page speed", which runs
// without the race detector: under it the large catalogues take minutes.
func skipRaced(t *testing.T) {
	t.Helper()
	t.Skip("speed is measured without -race")
}
