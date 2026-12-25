//go:build race

package web_test

import "testing"

// skipRaced leaves a test of speed to the CI step "Page speed", which runs
// without the race detector: under it the large catalogues take minutes.
func skipRaced(t *testing.T) {
	t.Helper()
	t.Skip("speed is measured without -race")
}
