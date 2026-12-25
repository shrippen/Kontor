//go:build race

package change_test

import "time"

// notOverLimit is wide with the race detector: it makes the database some 20 times slower,
// and on the busy runner of the CI again as much as twice.
const notOverLimit = 10 * time.Second
