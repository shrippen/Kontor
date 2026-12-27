package main

import (
	"log/slog"
	"sync/atomic"
	"time"

	"kontor/internal/db"
)

// mirrorWait is how long the runs of the backup wait for the second copy. It
// may go on beside them.
const mirrorWait = 5 * time.Minute

// mirror makes the second copy of the database. Its disk may hang, which must
// not keep the first from being made.
type mirror struct {
	wait time.Duration
	copy func()
	busy atomic.Bool
}

// newMirror returns nil without a second folder.
func (a *app) newMirror() *mirror {
	dir := a.set.DatabaseCopy
	if dir == "" {
		return nil
	}
	return &mirror{wait: mirrorWait, copy: func() {
		if err := db.Mirror(a.backups, dir, time.Now()); err != nil {
			slog.Error("copy the backup of kontor.db", "dir", dir, "err", err)
		}
	}}
}

// run copies, unless the last copy has yet to end.
func (m *mirror) run() {
	if m == nil {
		return
	}
	if !m.busy.CompareAndSwap(false, true) {
		slog.Error("the second copy of kontor.db does not end; does its disk hang?")
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer m.busy.Store(false)
		m.copy()
	}()
	select {
	case <-done:
	case <-time.After(m.wait):
	}
}
