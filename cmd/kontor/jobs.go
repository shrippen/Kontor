package main

import (
	"context"
	"log/slog"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
)

// revisedBeat is how often some albums are compared with MusicBrainz.
const revisedBeat = time.Hour

// noteCut notes the changes no writer is at any more, for the pages: one that a crash cut
// short and the repair could not reach, or one of another process that was killed.
func (a *app) noteCut(ctx context.Context) {
	tick := time.NewTicker(cutLook)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := a.changes.NoteCut(); err != nil {
			slog.Error("look for interrupted changes", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// rescan reads what changed in the library when the server starts, then every
// scan_every and when the API asks, so the pages follow the files without
// kontor scan. The audiobooks come after the music.
func (a *app) rescan(ctx context.Context) {
	tick := time.NewTicker(a.set.ScanEvery)
	defer tick.Stop()
	books := a.followMusic(ctx)
	for ctx.Err() == nil {
		result, err := a.scan(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("scan the library", "err", err)
		}
		if err == nil {
			slog.Info("library scanned", "albums", result.Albums, "read", result.Read, "gone", result.Gone)
		}
		books()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.rescans:
		}
	}
}

// followMusic reads each library of audiobooks whenever next is called, which
// waits for none. Each has a run of its own: a folder that does not answer
// holds up neither the music nor the others.
func (a *app) followMusic(ctx context.Context) (next func()) {
	for library, wake := range a.due {
		a.running.Go(func() { a.rescanBooks(ctx, library, wake) })
	}
	return func() {
		for _, wake := range a.due {
			ring(wake)
		}
	}
}

// ring wakes a run, or has it run again if it still reads.
func ring(wake chan<- struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (a *app) rescanBooks(ctx context.Context, library string, wake <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		a.care.AwaitFix(ctx, library) // each book it does rings again
		if ctx.Err() != nil {
			return
		}
		result, err := a.scanBooks(ctx, library)
		if err != nil && ctx.Err() == nil {
			slog.Error("scan the audiobooks", "err", err)
		}
		if err == nil {
			slog.Info("audiobooks scanned", "library", library, "books", result.Books, "read", result.Read, "gone", result.Gone)
		}
	}
}

// checkSound looks for damaged files of the library in the quiet hours
// (Z-02). It reads every file once, then only what is new or changed.
func (a *app) checkSound(ctx context.Context) {
	a.quietly(ctx, func(hours context.Context) {
		defer a.chores.begin(model.ChoreSound)()
		checked, damaged, err := a.library.CheckSound(hours)
		if err != nil && hours.Err() == nil {
			slog.Error("check the library for damage", "err", err)
		}
		slog.Info("library checked for damage", "files", checked, "damaged", damaged)
	})
}

// findDoubles takes the fingerprints of what is new in the same hours, then
// compares all (Z-06), also when the hours ended meanwhile.
func (a *app) findDoubles(ctx context.Context) {
	a.quietly(ctx, func(hours context.Context) {
		defer a.chores.begin(model.ChoreDoubles)()
		printed, err := a.library.PrintSound(hours)
		if err != nil && hours.Err() == nil {
			slog.Error("take the fingerprints", "err", err)
		}
		if ctx.Err() != nil {
			return
		}
		groups, err := a.library.FindDoubles()
		if err != nil {
			slog.Error("compare the fingerprints", "err", err)
		}
		slog.Info("library compared", "printed", printed, "doubles", groups)
	})
}

// findFakes measures where the highs of the new lossless files stop, in the
// same hours (Z-10).
func (a *app) findFakes(ctx context.Context) {
	a.quietly(ctx, func(hours context.Context) {
		defer a.chores.begin(model.ChoreFakes)()
		measured, err := a.library.MeasureCutoffs(hours)
		if err != nil && hours.Err() == nil {
			slog.Error("measure the highs", "err", err)
		}
		slog.Info("highs measured", "files", measured)
	})
}

// checkTags asks AcoustID in the same hours whether the library sounds like
// its tags say (#290).
func (a *app) checkTags(ctx context.Context) {
	a.quietly(ctx, func(hours context.Context) {
		defer a.chores.begin(model.ChoreTags)()
		asked, err := a.library.CheckTags(hours, time.Now())
		if err != nil && hours.Err() == nil {
			slog.Error("check the tags against the sound", "err", err)
		}
		if asked > 0 {
			slog.Info("tags checked against the sound", "albums", asked)
		}
	})
}

// suggest asks for music the library lacks, a few artists each night (#285).
func (a *app) suggest(ctx context.Context) {
	a.quietly(ctx, func(context.Context) {
		if err := a.finds.Ask(); err != nil {
			slog.Error("look for suggestions", "err", err)
		}
	})
}

// findConcerts asks for concerts of the artists due, each night (#378).
func (a *app) findConcerts(ctx context.Context) {
	a.quietly(ctx, func(context.Context) {
		if err := a.concerts.Ask(); err != nil {
			slog.Error("look for concerts", "err", err)
		}
	})
}

// renewVolumes asks again about series asked over a week ago, in the quiet
// hours (#372).
func (a *app) renewVolumes(ctx context.Context) {
	a.quietly(ctx, func(hours context.Context) {
		defer a.chores.begin(model.ChoreVolumes)()
		if err := a.volumes.Renew(hours, time.Now()); err != nil && hours.Err() == nil {
			slog.Error("renew the series", "err", err)
		}
	})
}

// lookForPlugins asks the owner's Git server for new versions: after the
// start, then each night, or each day without quiet hours (#478).
func (a *app) lookForPlugins(ctx context.Context) {
	look := func(ctx context.Context) {
		if err := a.supply.Look(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("look for new plugins", "err", err)
		}
	}
	look(ctx)
	if !a.set.CheckHours.Off() {
		a.quietly(ctx, look)
		return
	}
	tick := time.NewTicker(pluginBeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			look(ctx)
		}
	}
}

// pluginBeat is how often that is without quiet hours.
const pluginBeat = 24 * time.Hour

// quietly runs work once in each span of quiet hours; its ctx ends with them.
func (a *app) quietly(ctx context.Context, work func(hours context.Context)) {
	if a.set.CheckHours.Off() {
		return
	}
	for {
		wait, left := a.set.CheckHours.Next(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		hours, stop := context.WithTimeout(ctx, left)
		work(hours)

		// Not again in the same hours.
		<-hours.Done()
		stop()
		if ctx.Err() != nil {
			return
		}
	}
}

// checkRevised compares some albums each hour with MusicBrainz (Z-03), first
// once the library had time to be read.
func (a *app) checkRevised(ctx context.Context) {
	tick := time.NewTicker(revisedBeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		done := a.chores.begin(model.ChoreRevised)
		err := a.library.CheckRevised(ctx, a.source, a.set.ArtistLanguage, time.Now())
		done()
		if err != nil && ctx.Err() == nil {
			slog.Error("look for changed entries", "err", err)
		}
	}
}

// scan reads the library while no change runs.
func (a *app) scan(ctx context.Context) (library.Result, error) {
	result, err := a.library.ScanWithin(ctx, a.changes.Alone)
	a.noteScan(ctx, musicScan(result), err)
	return result, err
}

func musicScan(r library.Result) model.HealthScan {
	return model.HealthScan{Library: model.MusicLibrary, Items: r.Albums, Read: r.Read, Gone: r.Gone}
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

// tellNavidrome runs beside the server. stop asks a last time for what
// waits and returns once that is done.
func (a *app) tellNavidrome(ctx context.Context) (stop func()) {
	if a.set.Navidrome != "" && (a.keys.Get(navidromeUserEnv) == "" || a.keys.Get(navidromePasswordEnv) == "") {
		slog.Warn("Navidrome is NOT told about changes: set " + navidromeUserEnv + " and " + navidromePasswordEnv)
	}
	if a.refresh == nil {
		return func() {}
	}

	// Not ended by ctx: requests still served may change files.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.refresh.Run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// tellNow is for a command: ask once. The command has done its work, so a
// failure is only a warning.
func (a *app) tellNow(ctx context.Context) {
	if a.refresh == nil {
		return
	}
	if err := a.refresh.Flush(ctx); err != nil {
		slog.Warn("Navidrome may not have read the changes", "err", err)
	}
}
