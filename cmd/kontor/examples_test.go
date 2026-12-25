package main

import (
	"context"
	"testing"

	"kontor/internal/services/jobs"
	"kontor/internal/settings"
)

// The example of the path rules is worked out while read-only too, as it
// changes nothing, and no longer once the program ends.
func TestExamplesReadOnly(t *testing.T) {
	a := &app{set: settings.Settings{ReadOnly: true}, examples: jobs.New()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.work(ctx)

	waitFor(t, "the queue to serve", a.examples.Serving)
	cancel()
	waitFor(t, "the queue to end", func() bool { return !a.examples.Serving() })
}
