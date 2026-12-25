//go:build !race

package inbox

// raced says that the race detector runs: what takes how long is not
// measured then.
const raced = false
