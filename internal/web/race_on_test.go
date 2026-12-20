//go:build race

package web_test

// raceSlowdown is how much slower the race detector makes the code; Go
// names 2 to 20 times, the pages here run about 4 times slower.
const raceSlowdown = 10
