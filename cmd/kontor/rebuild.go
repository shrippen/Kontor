package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"kontor/internal/db"
	"kontor/internal/model"
)

// lockName is held in the config folder by the server and by a rebuild, so
// that never both work, also from two containers on one volume.
const lockName = "kontor.lock"

// copyTime tells when a kept copy was made: 2026-03-04 05:06.
const copyTime = "2006-01-02 15:04"

var errRuns = errors.New("the server or a rebuild is at work on this config folder; stop it first")

func (a *app) lockConfig() (release func(), err error) { return lockConfig(a.config) }

// lockConfig takes the lock without waiting; release gives it back.
func lockConfig(dir string) (release func(), err error) {
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		err = errRuns
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return func() { file.Close() }, nil
}

// rebuild reads the catalogue anew from the files (A-04). What only Kontor
// knows stays: it lies in other tables. A library that is not there fails as
// in any scan and keeps its catalogue. It copies kontor.db first and does not
// run beside the server (lockConfig).
func (a *app) rebuild(ctx context.Context, out io.Writer) error {
	release, err := a.lockConfig()
	if err != nil {
		return err
	}
	defer release()

	kept, err := db.Snapshot(a.db, a.backups)
	if err != nil {
		return fmt.Errorf("copy kontor.db first: %w", err)
	}
	said := "kontor.db as it was: " + oneLine(kept.Path)
	if !kept.Kept.IsZero() {
		said += " (older copy of " + kept.Kept.Format(copyTime) + " kept from a rebuild that broke off; no new one)"
	}
	fmt.Fprintln(out, said)
	if err := a.scanAs(ctx, out, model.ReadAll); err != nil {
		return err
	}
	return db.Rebuilt(a.backups)
}
