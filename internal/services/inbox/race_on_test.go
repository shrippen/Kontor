//go:build race

package inbox

// raceSlowdown is how much slower the race detector makes the code, mostly the
// database here.
const raceSlowdown = 20
