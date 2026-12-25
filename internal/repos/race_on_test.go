//go:build race

package repos_test

import "testing"

// skipRaced leaves a test of speed to the run without the race detector.
func skipRaced(t *testing.T) {
	t.Helper()
	t.Skip("speed is measured without -race")
}
