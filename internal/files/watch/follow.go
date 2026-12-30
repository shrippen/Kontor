package watch

import (
	"context"
	"log/slog"
	"time"
)

const (
	// Margin is what Follow waits longer than quiet after the last write, so
	// the folder counts as quiet.
	Margin = 5 * time.Second
	// Every looks anyway, for writes inotify does not see (another
	// machine writing into a network mount).
	Every = 10 * time.Minute
)

// Follow runs look at once, again after quiet, whenever nothing was written
// below the roots for quiet after a write, and every so often, until ctx ends.
func Follow(ctx context.Context, roots []string, quiet time.Duration, look func()) {
	changes, err := Changes(ctx, roots)
	if err != nil {
		slog.Warn("watch the inbox; looking every "+Every.String()+" only", "err", err)
	}
	pace(ctx, changes, quiet+Margin, Every, look)
}

// pace runs work at once, again after wait (what was written just before the
// start is quiet only then), wait after the last of a burst of changes, and on
// each beat, until ctx ends. A beat does not move a wait that runs. A nil
// changes only paces by the beat. Once ctx ended, no work begins.
func pace(ctx context.Context, changes <-chan struct{}, wait, beat time.Duration, work func()) {
	// A select may take a change or a beat that came with the end.
	begin := func() {
		if ctx.Err() == nil {
			work()
		}
	}
	begin()
	due := time.NewTimer(wait)
	defer due.Stop()
	tick := time.NewTicker(beat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			due.Reset(wait)
		case <-tick.C:
			begin()
		case <-due.C:
			begin()
		}
	}
}
