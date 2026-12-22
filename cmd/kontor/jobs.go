package main

import (
	"context"
	"log/slog"
	"time"

	"kontor/internal/services/inbox"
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

// watchInbox searches new albums in auto and preview (E-06) while the
// server runs, and imports what is sure in auto (E-01) unless the
// read-only switch is on. The search only reads; an import takes the lock of
// services/change.
func (a *app) watchInbox(ctx context.Context) {
	mode := inbox.AlsoImport
	if a.set.ReadOnly {
		mode = inbox.OnlySearch
	}
	a.inbox.Watch(ctx, mode)
}

// work does what the owner asks for on the pages (store, move, undo), one
// after the other; nothing while the read-only switch is on.
func (a *app) work(ctx context.Context) {
	if a.set.ReadOnly {
		return
	}
	a.queue.Serve(ctx)
}
