package main

import (
	"context"
	"testing"

	"kontor/internal/testkit"
)

// The example of the path rules is worked out while read-only too, as it
// changes nothing, and no longer once the program ends.
func TestExamplesReadOnly(t *testing.T) {
	config(t, testkit.Folders(t), true)
	a := opened(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.serveQueues(ctx)

	waitFor(t, "the queue to serve", a.examples.Serving)
	cancel()
	waitFor(t, "the queue to end", func() bool { return !a.examples.Serving() })
	a.running.Wait()
}
