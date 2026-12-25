//go:build !race

package inbox

import "testing"

// raced says that the race detector runs: what takes how long is not
// measured then.
const raced = false

// skipRaced leaves a test of speed to the run without the race detector.
func skipRaced(*testing.T) {}
