//go:build !race

package web_test

import "testing"

// raceSlowdown is 1 without the race detector.
const raceSlowdown = 1

// skipRaced lets a test of speed run.
func skipRaced(*testing.T) {}
