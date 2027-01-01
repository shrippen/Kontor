package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"syscall"
	"time"

	"kontor/internal/settings"
)

// Saved settings take effect with a restart of the program in its own place, so
// it needs nobody to start it, as Docker would:
//
//	page ─► a.again ─► wait for the writer ─► serve ends ─► exec ─► serve
//	                                                         └ fails: settings before, exec
//
// errAgain ends a run that is to begin anew.
var errAgain = errors.New("start again")

// writerWait is how long a restart waits for who changes files. Then it goes on
// as a stop does: the next start finishes what was interrupted.
const writerWait = 10 * time.Minute

// pageTime is what the browser gets to load all of the page that waits for the
// restart; without its script it would wait for ever.
const pageTime = 2 * time.Second

// untilQuiet waits until no change runs; nil if the program is to stop instead.
func (a *app) untilQuiet(ctx context.Context) error {
	slog.Info("the settings were saved: kontor starts again once nothing writes")
	select {
	case <-time.After(pageTime):
	case <-ctx.Done():
		return nil
	}

	quiet := make(chan struct{})
	go func() {
		defer close(quiet)
		if err := a.changes.Alone(func() error { return nil }); err != nil {
			slog.Warn("nobody can tell whether a change runs", "err", err)
		}
	}()
	select {
	case <-quiet:
	case <-time.After(writerWait):
		slog.Warn("a change still runs; the next start finishes it")
	case <-ctx.Done():
		return nil
	}
	return errAgain
}

// startAgain runs the program anew in this process; it only returns if that
// fails.
func startAgain() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(self, os.Args, os.Environ())
}

// serveOnTrial is the command serve. Settings saved on a page that keep it from
// running are taken back, and it starts again with those before.
func serveOnTrial(ctx context.Context) error {
	dir := configDir()
	trial, err := settings.Starting(dir)
	if err != nil {
		slog.Error("look whether the settings are new", "err", err)
	}

	a, err := open()
	if err == nil {
		defer a.db.Close()
		err = a.serve(ctx)
	}
	if !trial || err == nil || errors.Is(err, errAgain) {
		return err
	}
	// Settled: it ran, so what ended it later is no matter of the settings.
	if taken, back := settings.TakeBackTried(dir, err); back != nil || !taken {
		return errors.Join(err, back)
	}
	slog.Error("kontor does not start with the saved settings: it takes those before", "err", err)
	return errAgain
}
