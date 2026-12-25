package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// How long a stop may take. Docker kills 10 s after it asked to stop.
//
//	pages: open requests ── pagesTimeout ──► cut off
//	work beside the server ────────────────► stopTimeout - tellReserve
//	then Navidrome is told ────────────────► stopTimeout
const (
	stopTimeout  = 8 * time.Second
	pagesTimeout = 3 * time.Second // for open requests
	tellReserve  = 2 * time.Second // of stopTimeout, to tell Navidrome last
)

// start runs work beside the server, which waits for it when it stops.
func (a *app) start(ctx context.Context, work func(context.Context)) {
	a.running.Go(func() { work(ctx) })
}

// stop ends the server in order: the pages, what runs beside them, then tell
// for Navidrome, as that work may change files. The work was told to stop
// before; all is over within stopTimeout.
func (a *app) stop(server *http.Server, tell func()) error {
	all, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	most, cancelMost := context.WithTimeout(all, stopTimeout-tellReserve)
	defer cancelMost()

	err := closePages(server)
	if !await(most, a.running.Wait) {
		slog.Warn("stopped while work still ran; the next start repairs an unfinished change")
	}
	if !await(all, tell) {
		slog.Warn("Navidrome did not answer in time; it may not know of the last changes")
	}
	return err
}

// closePages waits a while for the open requests, then cuts them off. That is
// no failure of the server.
func closePages(server *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), pagesTimeout)
	defer cancel()
	err := server.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	slog.Info("open requests were cut off")
	return server.Close()
}

// await runs wait and returns once it is over, or false once ctx ends.
func await(ctx context.Context, wait func()) bool {
	over := make(chan struct{})
	go func() {
		defer close(over)
		wait()
	}()
	select {
	case <-over:
		return true
	case <-ctx.Done():
		return false
	}
}
