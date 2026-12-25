//go:build !race

package change_test

import "time"

// notOverLimit is how long a page may look for changes that failed or are not over.
const notOverLimit = time.Second
