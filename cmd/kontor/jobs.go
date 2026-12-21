package main

import (
	"context"
	"kontor/internal/services/inbox"
	"log/slog"
	"time"

	"kontor/internal/services/library"
)

// rescan reads what changed in the library when the server starts and then
// every scan_every, so the pages follow the files without kontor scan.
func (a *app) rescan(ctx context.Context) {
	tick := time.NewTicker(a.set.ScanEvery)
	defer tick.Stop()
	for {
		result, err := a.scan(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("scan the library", "err", err)
		}
		if err == nil {
			slog.Info("library scanned", "albums", result.Albums, "read", result.Read, "gone", result.Gone)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// scan reads the library while no change runs (ARCHITECTURE: two runs never
// hold the same folder).
func (a *app) scan(ctx context.Context) (library.Result, error) {
	return a.library.ScanWithin(ctx, a.changes.Alone)
}

const (
	// inboxSettle is the wait after the last write in the inbox: a
	// moment more than the quiet time, so the folder counts as quiet.
	inboxSettle = inbox.Quiet + 5*time.Second
	// inboxEvery looks anyway, for writes inotify does not see (another
	// machine writing into a network mount).
	inboxEvery = 10 * time.Minute
)

// watchInbox searches new albums in auto and preview (E-06) while the
// server runs: at start, after each write once the folder is quiet, and
// every inboxEvery. It only reads, so it needs no lock.
func (a *app) watchInbox(ctx context.Context) {
	changes, err := a.inbox.Changes(ctx)
	if err != nil {
		slog.Warn("watch the inbox; looking every "+inboxEvery.String()+" only", "err", err)
	}
	pace(ctx, changes, inboxSettle, inboxEvery, func() {
		if err := a.inbox.Refresh(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("search the inbox", "err", err)
		}
	})
}

// pace runs work at once, settle after the last of a burst of changes,
// and every so often, until ctx ends. A nil changes only paces by time.
func pace(ctx context.Context, changes <-chan struct{}, settle, every time.Duration, work func()) {
	due := time.NewTimer(0)
	defer due.Stop()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			due.Reset(settle)
		case <-tick.C:
			due.Reset(0)
		case <-due.C:
			work()
		}
	}
}
