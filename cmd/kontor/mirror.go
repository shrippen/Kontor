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
	late func() // called when a copy ends that was not waited for
	busy atomic.Bool
}

// newMirror returns nil without a second folder.
func (a *app) newMirror() *mirror {
	dir := a.set.DatabaseCopy
	if dir == "" {
		return nil
	}
	checked := false // by one copy at a time: see busy
	return &mirror{wait: mirrorWait, late: a.tellBackup, copy: func() {
		// Its disk may not have answered at the start. Only until a check
		// counted: it asks every folder of music and books, and one that hangs
		// would hold back every copy. It counts if music, books and the
		// other folders were there, and the copy went where it was asked.
		there := false
		if !checked {
			there = a.set.LibrariesThere()
			if err := a.set.CheckCopy(); err != nil {
				slog.Error("no second copy of kontor.db", "err", err)
				return
			}
		}
		if err := db.Mirror(a.backups, dir, time.Now()); err != nil {
			slog.Error("copy the backup of kontor.db", "dir", dir, "err", err)
			return
		}
		checked = checked || there
	}}
}

// run copies, unless the last copy has yet to end.
func (m *mirror) run() {
	if m == nil {
		return
	}
	if !m.busy.CompareAndSwap(false, true) {
		slog.Error("the second copy of kontor.db does not end; does a disk hang, its own or one of music or books?")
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
		go func() { <-done; m.late() }()
	}
}

// tellBackup has measure look at the age of the copies.
func (a *app) tellBackup() {
	select {
	case a.backedUp <- struct{}{}:
	default: // measure has yet to take the last one
	}
}
