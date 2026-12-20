package main

import (
	"context"
	"log/slog"
	"time"
)

// rescan reads what changed in the library when the server starts and then
// every scan_every, so the pages follow the files without kontor scan.
func (a *app) rescan(ctx context.Context) {
	tick := time.NewTicker(a.set.ScanEvery)
	defer tick.Stop()
	for {
		result, err := a.library.Scan(ctx)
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
