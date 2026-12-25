package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/navidrome"
	"kontor/internal/drivers/notify"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/watch"
	"kontor/internal/settings"
)

// notifyEnv is where messages go (B-04), an Apprise or webhook address. It
// is a secret: only ever in the environment and in memory.
const notifyEnv = "KONTOR_NOTIFY_URL"

// revisedBeat is how often some albums are compared with MusicBrainz.
const revisedBeat = time.Hour

// The Navidrome login is only ever in the environment and in memory.
const (
	navidromeUserEnv     = "KONTOR_NAVIDROME_USER"
	navidromePasswordEnv = "KONTOR_NAVIDROME_PASSWORD"
)

// noteCut notes the changes no writer is at any more, for the pages: one that a crash cut
// short and the repair could not reach, or one of another process that was killed.
func (a *app) noteCut(ctx context.Context) {
	tick := time.NewTicker(cutLook)
	defer tick.Stop()
	for {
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

// rescan reads what changed in the library when the server starts and then
// every scan_every, so the pages follow the files without kontor scan. The
// audiobooks come after the music.
func (a *app) rescan(ctx context.Context) {
	tick := time.NewTicker(a.set.ScanEvery)
	defer tick.Stop()
	books := a.followMusic(ctx)
	for {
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
		}
	}
}

// followMusic reads each library of audiobooks whenever next is called, which
// waits for none. Each has a run of its own: a folder that does not answer
// holds up neither the music nor the others.
func (a *app) followMusic(ctx context.Context) (next func()) {
	for library, wake := range a.due {
		go a.rescanBooks(ctx, library, wake)
	}
	return func() {
		for _, wake := range a.due {
			ring(wake)
		}
	}
}

// followBooks has a library of audiobooks read again after each of its
// changes: a book that came in or was taken back is on the shelf at once.
func followBooks(libraries change.Libraries) map[string]chan struct{} {
	out := map[string]chan struct{}{}
	for name, changes := range libraries {
		if name == model.MusicLibrary {
			continue
		}
		wake := make(chan struct{}, 1)
		out[name] = wake
		changes.OnApplied(func([]string) { ring(wake) })
	}
	return out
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
		a.books.AwaitFix(ctx, library) // each book it does rings again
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
		checked, damaged, err := a.library.CheckSound(hours)
		over := hours.Err() != nil
		if err != nil && !over {
			slog.Error("check the library for damage", "err", err)
		}
		slog.Info("library checked for damage", "files", checked, "damaged", damaged)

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

// newWatch watches artists and sends the messages, also about what the inbox
// found. Its run (artists.Run) asks every artist once a day, also while
// read-only: it changes no music.
func newWatch(d *sql.DB, mb *musicbrainz.Client, in *inbox.Service, getter watch.Getter) *watch.Service {
	var sender watch.Sender
	if address := os.Getenv(notifyEnv); address != "" {
		client, err := notify.New(address, nil)
		if err != nil {
			slog.Warn("no messages are sent", "variable", notifyEnv, "err", err)
		} else {
			sender = client
		}
	}
	artists := watch.New(repos.NewWatched(d), repos.NewAlbums(d), mb, sender, getter)
	if sender != nil {
		in.OnHit(artists.Report)
	}
	return artists
}

// work does what the owner asks for on the pages (store, move, undo), one
// after the other; nothing while the read-only switch is on. The example of the
// path rules changes nothing and has its own queue, so no music waits for it.
func (a *app) work(ctx context.Context) {
	go a.examples.Serve(ctx)
	if a.set.ReadOnly {
		return
	}
	a.queue.Serve(ctx)
}

// workBooks is work for the audiobooks, whose joining takes long. The looks around
// the books change nothing, so they go on while read-only.
func (a *app) workBooks(ctx context.Context) {
	go a.looks.Serve(ctx)
	if a.set.ReadOnly {
		return
	}
	go a.asks.Serve(ctx)
	go a.fixes.Serve(ctx)
	a.joins.Serve(ctx)
}

// getAlbums runs the downloads of the plugins beside the server. stop ends
// them and returns once no plugin is left.
func (a *app) getAlbums(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.fetch.Serve(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// newRefresh tells Navidrome about changes (A-07), or is nil: no address,
// no login, or read-only, where nothing changes.
func newRefresh(set settings.Settings) *library.Refresh {
	client := newNavidrome(set)
	if set.ReadOnly || client == nil {
		return nil
	}
	return library.NewRefresh(client)
}

// newNavidrome is nil without an address or a login.
func newNavidrome(set settings.Settings) *navidrome.Client {
	user, password := os.Getenv(navidromeUserEnv), os.Getenv(navidromePasswordEnv)
	if set.Navidrome == "" || user == "" || password == "" {
		return nil
	}
	return navidrome.New(set.Navidrome, user, password, set.NavidromeLibrary)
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
