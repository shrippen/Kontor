package db

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	journalExt = "-journal"
)

// Backup writes the day's copy of the database into dir, once a day, and
// removes all but the last keepDays (A-04). VACUUM INTO writes a consistent
// copy while others read and write. The copy holds the password's hash, so
// only the owner may read it.
func Backup(d *sql.DB, dir string, now time.Time) error {
	// A folder that was there before keeps its rights; a copy being
	// written must not be readable by others for a moment.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, copyPrefix+now.Format(copyDay)+copyExt)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := write(d, path); err != nil {
			return err
		}
	}
	return prune(dir, now)
}

// write copies into a .part file and renames it, so a copy that exists is
// whole. A copy that fails (disk full) is removed at once, so it does not
// keep the disk full for kontor.db.
func write(d *sql.DB, path string) error {
	part := path + partExt
	removeParts(part)
	err := copyTo(d, part)
	if err != nil {
		removeParts(part)
	}
	return err
}

func copyTo(d *sql.DB, part string) error {
	if _, err := d.Exec("VACUUM INTO ?", part); err != nil {
		return err
	}
	if err := os.Chmod(part, 0o600); err != nil {
		return err
	}
	return os.Rename(part, part[:len(part)-len(partExt)])
}

// removeParts removes a part and the journal SQLite keeps beside it.
func removeParts(part string) {
	os.Remove(part)
	os.Remove(part + journalExt)
}

// prune removes parts left by a copy broken off, and all but the last
// keepDays copies. Only names with a date up to now count: the owner's own
// files stay, and a copy from a clock that ran ahead does not take a place.
func prune(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var copies []string
	for _, e := range entries {
		name := e.Name()
		base := strings.TrimSuffix(strings.TrimSuffix(name, journalExt), partExt)
		date, ok := dated(base, now.Location())
		switch {
		case !ok:
		case base != name:
			os.Remove(filepath.Join(dir, name))
		case !date.After(now):
			copies = append(copies, name)
		}
	}

	slices.Sort(copies)
	for _, old := range copies[:max(len(copies)-keepDays, 0)] {
		if err := os.Remove(filepath.Join(dir, old)); err != nil {
			return err
		}
	}
	return nil
}

// dated reads the day out of a copy's name, kontor-2026-12-20.db, in the
// zone the names were written in.
func dated(name string, zone *time.Location) (time.Time, bool) {
	day, ok := strings.CutPrefix(name, copyPrefix)
	day, isCopy := strings.CutSuffix(day, copyExt)
	if !ok || !isCopy {
		return time.Time{}, false
	}
	date, err := time.ParseInLocation(copyDay, day, zone)
	return date, err == nil
}
