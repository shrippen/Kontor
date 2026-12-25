//go:build !race

package inbox

// raceSlowdown is 1 without the race detector.
const raceSlowdown = 1
