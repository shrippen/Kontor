package db

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	walExt = "-wal"
	shmExt = "-shm"

	// A database that is replaced stays beside the new one:
	// kontor.db.before-2026-12-27T10-04-05
	replacedMark = ".before-"
	replacedTime = "2006-01-02T15-04-05"
)

// ErrDamaged means a copy cannot be used: SQLite finds faults in it.
var ErrDamaged = errors.New("the copy is damaged")

// Stored is a copy of the database in a folder of backups.
type Stored struct {
	Path string
	Size int64
	Made time.Time
}

// Copies lists the copies in the folders, the newest first. A folder that is
// not there has none; one that cannot be read is an error beside those found.
func Copies(dirs ...string) ([]Stored, error) {
	var out []Stored
	var failed error
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
			continue
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), copyPrefix) || !strings.HasSuffix(e.Name(), copyExt) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				failed = errors.Join(failed, err)
				continue
			}
			out = append(out, Stored{Path: filepath.Join(dir, e.Name()), Size: info.Size(), Made: info.ModTime()})
		}
	}
	slices.SortStableFunc(out, func(a, b Stored) int { return cmp.Or(b.Made.Compare(a.Made), cmp.Compare(a.Path, b.Path)) })
	return out, failed
}

// Restore puts a copy in the place of the database at path. No program may have
// that open. kept is where the replaced one lies then, "" if there was none:
//
//	copy ─► kontor.db.part, checked ─► kontor.db copied to kept ─► part takes its place
//
// Who gets in stays as it is now, not as it was, see keepAccess.
// Until the last step kontor.db is there and whole, or its kept copy is.
func Restore(path, from string, now time.Time) (kept string, access Access, err error) {
	part := path + partExt
	defer removeParts(part)
	removeParts(part)
	if err := duplicate(from, part); err != nil {
		return "", access, err
	}
	if err := verify(part); err != nil {
		return "", access, fmt.Errorf("%s: %w", from, err)
	}
	if err := holdOpen(part); err != nil {
		return "", access, err
	}

	current := ""
	if exists(path) {
		kept = path + replacedMark + now.Format(replacedTime)
		if exists(kept) {
			return "", access, fmt.Errorf("%w: %s", fs.ErrExist, kept)
		}
		if err := duplicate(path, kept); err != nil {
			removeParts(kept)
			return "", access, fmt.Errorf("keep the database there is: %w", err)
		}
		if err := syncDir(filepath.Dir(path)); err != nil {
			return kept, access, err
		}
		current = path
	}
	if access, err = keepAccess(part, current); err != nil {
		return kept, access, err
	}
	// SQLite would write what waits in these into the new one.
	for _, ext := range []string{walExt, shmExt, journalExt} {
		if err := os.Remove(path + ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return kept, access, err
		}
	}
	if err := os.Rename(part, path); err != nil {
		return kept, access, err
	}
	return kept, access, syncDir(filepath.Dir(path))
}

// duplicate copies a database with what SQLite keeps beside it. The new file is
// only the owner's; one that is there is an error.
func duplicate(from, to string) error {
	if err := copyFile(from, to); err != nil {
		return err
	}
	for _, ext := range []string{walExt, journalExt} {
		if err := copyFile(from+ext, to+ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// MetaResting in meta: nothing is taken in without the owner, see holdOpen.
const MetaResting = "resting"

// holdOpen keeps the program from acting on what the copy does not know. A change
// at work when it was made ended since, so it is not gone on with: the files tell
// how it ended (services/change). And what the owner took back since would be
// taken in again by itself, so nothing is until he says so. Downloads it had in
// line may have come since: they wait for him.
func holdOpen(path string) error {
	d, err := sql.Open("sqlite3", (&url.URL{Scheme: "file", OmitHost: true, Path: path}).String())
	if err != nil {
		return err
	}
	_, held := d.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, '1')", MetaResting)
	_, err = d.Exec("UPDATE changes SET state = ?, note = ? WHERE state IN (?, ?)", model.StateStuck, model.NoteRestored, model.StateRunning, model.StateReverting)
	return errors.Join(held, err, pauseDownloads(d), d.Close())
}

// pauseDownloads has those in line wait; an old copy may know none.
func pauseDownloads(d *sql.DB) error {
	var known bool
	if err := d.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = 'downloads')").Scan(&known); err != nil || !known {
		return err
	}
	_, err := d.Exec("UPDATE downloads SET state = ? WHERE state IN (?, ?)", model.DownloadPaused, model.DownloadWaiting, model.DownloadRunning)
	return err
}

// verify reads a whole copy and says whether it is a sound database of this
// program or an older one. It writes what waits beside the copy into it, so
// that one file is left.
func verify(path string) error {
	d, err := sql.Open("sqlite3", (&url.URL{Scheme: "file", OmitHost: true, Path: path}).String())
	if err != nil {
		return err
	}
	return errors.Join(sound(d), d.Close())
}

func sound(d *sql.DB) error {
	d.SetMaxOpenConns(1) // the pragma is of a connection
	var mode, said string
	if err := d.QueryRow("PRAGMA journal_mode = delete").Scan(&mode); err != nil {
		return fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	if err := d.QueryRow("PRAGMA integrity_check(1)").Scan(&said); err != nil {
		return fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	if said != "ok" {
		return fmt.Errorf("%w: %s", ErrDamaged, said)
	}

	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	var version, tables int
	if err := d.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf("database version %d is newer than this program (%d)", version, len(names))
	}
	if err := d.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name IN ('changes', 'steps')").Scan(&tables); err != nil {
		return err
	}
	if tables < 2 {
		return errors.New("not a database of Kontor")
	}
	return nil
}
