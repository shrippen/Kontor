package main

import (
	"context"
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

// inboxEvery is how often the inbox is looked at for albums to search.
const inboxEvery = 30 * time.Second

// watchInbox searches new albums in auto and preview (E-06) while the
// server runs. It only reads, so it needs no lock.
func (a *app) watchInbox(ctx context.Context) {
	tick := time.NewTicker(inboxEvery)
	defer tick.Stop()
	for {
		if err := a.inbox.Refresh(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("search the inbox", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
