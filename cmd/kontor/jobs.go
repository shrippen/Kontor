package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// The names of the queues that outlive a restart, in the journal.
const (
	changesQueue  = "changes"
	followsQueue  = "follows"
	runsQueue     = "runs"
	measuresQueue = "measures"
	wordsQueue    = "words"
	sweepsQueue   = "sweeps"
	joinsQueue    = "joins"
	fixesQueue    = "fixes"
	checksQueue   = "checks"
)

// restoreJobs has the owner's requests kept from now on and queues those a
// restart cut off. Call it after the pages are wired and before anything is
// served. Read-only, the queues that write are not served: their jobs
// stay as they are.
func (a *app) restoreJobs() {
	journal := repos.NewJobs(a.db)
	restore := func(queue *jobs.Queue, name string) {
		queue.Keep(name, journal)
		if err := queue.Restore(); err != nil {
			slog.Error("restore the jobs", "queue", name, "err", err)
		}
	}
	// Served while read-only too, see work and workBooks.
	restore(a.follows, followsQueue)
	restore(a.words, wordsQueue)
	restore(a.sweeps, sweepsQueue)
	restore(a.checks, checksQueue)
	if a.set.ReadOnly {
		return
	}
	restore(a.queue, changesQueue)
	restore(a.runs, runsQueue)
	restore(a.measures, measuresQueue)
	restore(a.joins, joinsQueue)
	restore(a.fixes, fixesQueue)
}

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
		if err := a.library.CheckRevised(ctx, a.source, a.set.ArtistLanguage, time.Now()); err != nil && ctx.Err() == nil {
			slog.Error("look for changed entries", "err", err)
		}
	}
}

// scan reads the library while no change runs (ARCHITECTURE: two runs never
// hold the same folder).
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

// work does what the owner asks for on the pages (store, move, undo), one
// after the other; nothing while the read-only switch is on. The example of the
// path rules changes nothing and has its own queue, so no music waits for it.
// The rest waits for the repair: jobs that came back ask what was done before.
func (a *app) work(ctx context.Context) {
	a.start(ctx, a.examples.Serve)
	if a.set.ReadOnly {
		return
	}
	for _, queue := range []*jobs.Queue{a.runs, a.measures, a.queue} {
		queue.After(a.repaired)
	}
	a.start(ctx, a.runs.Serve)
	a.start(ctx, a.measures.Serve)
	a.queue.Serve(ctx)
}

// workBooks is work for the audiobooks, whose joining takes long. The looks around
// the books and the check of the originals change nothing, so they go on while
// read-only.
func (a *app) workBooks(ctx context.Context) {
	a.start(ctx, a.looks.Serve)
	a.start(ctx, a.checks.Serve)
	if a.set.ReadOnly {
		return
	}
	a.start(ctx, a.asks.Serve)
	a.start(ctx, a.fixes.Serve)
	a.joins.Serve(ctx)
}

// tellNavidrome runs beside the server. stop asks a last time for what
// waits and returns once that is done.
func (a *app) tellNavidrome(ctx context.Context) (stop func()) {
	if a.set.Navidrome != "" && (os.Getenv(navidromeUserEnv) == "" || os.Getenv(navidromePasswordEnv) == "") {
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
