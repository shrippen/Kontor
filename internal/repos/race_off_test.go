//go:build !race

package repos_test

import "testing"

// skipRaced leaves a test of speed to the run without the race detector.
func skipRaced(*testing.T) {}
