package db

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// keepDays is how many daily copies stay; older ones are removed.
const keepDays = 7

// Names of the copies: kontor-2026-12-20.db, written as .part first.
const (
	copyPrefix = "kontor-"
	copyExt    = ".db"
	copyDay    = "2006-01-02"
	partExt    = ".part"
)

// Backup writes the day's copy of the database into dir, once a day, and
// removes all but the last keepDays (A-04). VACUUM INTO writes a consistent
// copy while others read and write. The copy holds the password's hash, so
// only the owner may read it.
func Backup(d *sql.DB, dir string, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, copyPrefix+now.Format(copyDay)+copyExt)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := write(d, path); err != nil {
			return err
		}
	}
	return prune(dir)
}

// write copies into a .part file and renames it, so a copy that exists is
// whole.
func write(d *sql.DB, path string) error {
	part := path + partExt
	os.Remove(part)
	if _, err := d.Exec("VACUUM INTO ?", part); err != nil {
		return err
	}
	if err := os.Chmod(part, 0o600); err != nil {
		return err
	}
	return os.Rename(part, path)
}

// prune removes the oldest copies; the date in the name sorts them.
func prune(dir string) error {
	copies, err := filepath.Glob(filepath.Join(dir, copyPrefix+"*"+copyExt))
	if err != nil || len(copies) <= keepDays {
		return err
	}
	slices.Sort(copies)
	for _, old := range copies[:len(copies)-keepDays] {
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	return nil
}
