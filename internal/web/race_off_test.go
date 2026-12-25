//go:build !race

package web_test

import "testing"

// skipRaced lets a test of speed run.
func skipRaced(*testing.T) {}
