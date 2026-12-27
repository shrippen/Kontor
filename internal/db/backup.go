package db

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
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

// The second folder is marked, as the mount point of a disk that is not mounted
// is a folder too:
//
//	other disk/.kontor-copies    laid by the first copy, needed from then on
//	backups/copy-folder.yaml     each folder with its mark; another one is new
const (
	mirrorMark = model.OwnPrefix + "copies"
	mirrorNote = "copy-folder.yaml"
)

// ErrUnmarked means the second folder lost its mark.
var ErrUnmarked = errors.New("the mark " + mirrorMark + " is missing: is the disk mounted? If this folder is right, put it there as an empty file")

// leftOut are the tables the copy has empty: prints are large, and made anew
// from the files; jobs would be done again when a copy is put back.
var leftOut = []string{"prints", "jobs"}

// Backup writes the day's copy of the database into dir, once a day, and
// removes all but the last keepDays (A-04). VACUUM INTO writes a consistent
// copy while others read and write. The copy holds the password's hash, so
// only the owner may read it.
func Backup(d *sql.DB, dir string, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	closed := closeDir(dir)

	path := filepath.Join(dir, copyPrefix+now.Format(copyDay)+copyExt)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := write(d, path); err != nil {
			return errors.Join(closed, err)
		}
	}
	return errors.Join(closed, prune(dir, now))
}

// Newest is when the last daily copy in dir was written; zero: there is none.
func Newest(dir string) (time.Time, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}

	var newest time.Time
	for _, e := range entries {
		if _, isCopy := dated(e.Name(), time.Local); !isCopy {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return time.Time{}, err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest, nil
}

// Mirror brings the day's copy from dir to another folder too, best on another
// disk, and removes all but the last keepDays there. The folder must be there:
// made here, it could lie below the mount point of a disk that is not mounted.
func Mirror(dir, to string, now time.Time) error {
	info, err := os.Stat(to)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is no folder", to)
	}

	if Unmarked(dir, to) {
		return fmt.Errorf("%w %s", ErrUnmarked, filepath.Join(to, mirrorMark))
	}

	name := copyPrefix + now.Format(copyDay) + copyExt
	path := filepath.Join(to, name)
	if exists(path) {
		return errors.Join(layMark(dir, to), prune(to, now))
	}
	part := path + partExt
	removeParts(part)
	defer removeParts(part)
	if err := copyFile(filepath.Join(dir, name), part); err != nil {
		return err
	}
	// Read back: the other disk may be the bad one.
	if err := verify(part); err != nil {
		return err
	}
	if err := os.Rename(part, path); err != nil {
		return err
	}
	return errors.Join(layMark(dir, to), prune(to, now))
}

// Unmarked says whether the second folder got a mark once and has it no more:
// none, or that of another place. An empty one is laid by the owner.
func Unmarked(dir, to string) bool {
	noted, known := notedMarks(dir)[filepath.Clean(to)]
	if !known {
		return false
	}
	has, err := os.ReadFile(filepath.Join(to, mirrorMark))
	return err != nil || len(has) > 0 && string(has) != noted
}

// layMark marks the second folder, unless it is, and notes its mark. An empty
// one gets a value, so that one left in the mount point counts no longer; if
// it cannot be written, it stays as the owner laid it.
func layMark(dir, to string) error {
	path := filepath.Join(to, mirrorMark)
	has, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	laid := err == nil
	mark := string(has)
	if mark == "" {
		mark = rand.Text()
		if err := os.WriteFile(path, []byte(mark), 0o600); err != nil && !laid {
			return err
		} else if err != nil {
			mark = ""
		}
	}

	marks := notedMarks(dir)
	if noted, known := marks[filepath.Clean(to)]; known && noted == mark {
		return nil
	}
	marks[filepath.Clean(to)] = mark
	out, err := yaml.Marshal(marks)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, mirrorNote), out, 0o600)
}

// notedMarks are the marks laid so far, by folder; none if they cannot be read.
func notedMarks(dir string) map[string]string {
	marks := map[string]string{}
	noted, err := os.ReadFile(filepath.Join(dir, mirrorNote))
	if err != nil || yaml.Unmarshal(noted, &marks) != nil || marks == nil {
		return map[string]string{}
	}
	return marks
}

// beforeName is the copy made before the catalogue is built anew. It has no
// date, so it is never taken for one of the days. unfinishedName lies beside
// it from the copy until a rebuild ends well.
const (
	beforeName     = copyPrefix + "before-rebuild" + copyExt
	unfinishedName = copyPrefix + "before-rebuild.unfinished"
)

// Copy is what Snapshot left in the backups.
type Copy struct {
	Path string
	Kept time.Time // of an older copy that stayed; zero: written now
}

// Snapshot writes a copy of the database into dir now, over the one before.
// After a rebuild broken off the one before stays: the database is half built
// since.
func Snapshot(d *sql.DB, dir string) (Copy, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Copy{}, err
	}
	out, mark := Copy{Path: filepath.Join(dir, beforeName)}, filepath.Join(dir, unfinishedName)
	closed := closeDir(dir)
	if info, err := os.Stat(out.Path); err == nil && exists(mark) {
		out.Kept = info.ModTime()
		return out, closed
	}

	if err := write(d, out.Path); err != nil {
		return out, errors.Join(closed, err)
	}
	return out, errors.Join(closed, os.WriteFile(mark, nil, 0o600))
}

// Rebuilt lets the next Snapshot replace the copy: the rebuild ended well.
func Rebuilt(dir string) error { return os.Remove(filepath.Join(dir, unfinishedName)) }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// closeDir makes a folder that was there before owner-only, so a copy is
// not readable by others while it is written. A link is left alone: the
// folder it points to is not Kontor's. If the rights cannot be changed the
// copy is made all the same, and the error reported.
func closeDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || info.Mode()&fs.ModeSymlink != 0 || info.Mode().Perm()&0o077 == 0 {
		return err
	}
	return os.Chmod(dir, 0o700)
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

// copyTo makes the part owner-only before SQLite writes into it, so it is
// never readable by others, also in a folder open to them.
func copyTo(d *sql.DB, part string) error {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := d.Exec("VACUUM INTO ?", part); err != nil {
		return err
	}
	if err := shrink(part); err != nil {
		return err
	}
	if err := verify(part); err != nil {
		return err
	}
	return os.Rename(part, part[:len(part)-len(partExt)])
}

// shrink empties the tables left out of the copy and gives their space back.
func shrink(part string) error {
	d, err := sql.Open("sqlite3", (&url.URL{Scheme: "file", OmitHost: true, Path: part}).String())
	if err != nil {
		return err
	}
	for _, table := range leftOut {
		if _, err := d.Exec("DELETE FROM " + table); err != nil {
			return errors.Join(err, d.Close())
		}
	}
	_, err = d.Exec("VACUUM")
	return errors.Join(err, d.Close())
}

// removeParts removes a part and what SQLite keeps beside it.
func removeParts(part string) {
	for _, ext := range []string{"", journalExt, walExt, shmExt} {
		os.Remove(part + ext)
	}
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
		base, isPart := strings.CutSuffix(name, partExt+journalExt)
		if !isPart {
			base, isPart = strings.CutSuffix(name, partExt)
		}
		date, ok := dated(base, now.Location())
		switch {
		case !ok:
		case isPart:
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
