//go:build race

package inbox

import "testing"

// raced says that the race detector runs: what takes how long is not
// measured then.
const raced = true

// skipRaced leaves a test of speed to the run without the race detector.
func skipRaced(t *testing.T) {
	t.Helper()
	t.Skip("speed is measured without -race")
}
