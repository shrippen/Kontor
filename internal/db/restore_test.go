package db

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var restoreDay = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

// marked is a new database at path with a mark in it, open.
func marked(t *testing.T, path, mark string) *sql.DB {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	setMark(t, d, mark)
	return d
}

func setMark(t *testing.T, d *sql.DB, mark string) {
	t.Helper()
	if _, err := d.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES ('mark', ?)", mark); err != nil {
		t.Fatal(err)
	}
}

func markOf(t *testing.T, path string) (mark string) {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.QueryRow("SELECT value FROM meta WHERE name = 'mark'").Scan(&mark); err != nil {
		t.Fatal(err)
	}
	return mark
}

// spoil overwrites the middle of a file.
func spoil(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(data) / 4; i < len(data)*3/4; i++ {
		data[i] = 0xA5
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A copy takes the place of the database; what was there stays whole beside it,
// even what SQLite had only in the -wal file, and can be put back itself.
func TestRestore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.db")
	d := marked(t, path, "old")
	backups := filepath.Join(dir, "backups")
	if err := Backup(d, backups, restoreDay); err != nil {
		t.Fatal(err)
	}
	setMark(t, d, "new")

	// As after a crash: the files as they are while the database is open.
	crashed := filepath.Join(t.TempDir(), "kontor.db")
	if err := duplicate(path, crashed); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(crashed + walExt); err != nil || info.Size() == 0 {
		t.Fatal("the test leaves nothing in the -wal file", err)
	}

	from := filepath.Join(backups, "kontor-2026-12-20.db")
	kept, _, err := Restore(crashed, from, restoreDay)
	if err != nil {
		t.Fatal(err)
	}
	if got := markOf(t, crashed); got != "old" {
		t.Errorf("restored %q", got)
	}
	if _, err := os.Stat(from); err != nil {
		t.Error("the copy is gone:", err)
	}
	if info, err := os.Stat(crashed); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", info.Mode(), err)
	}

	if _, _, err := Restore(crashed, kept, restoreDay.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := markOf(t, crashed); got != "new" {
		t.Errorf("put back %q", got)
	}
}

// What is no sound database of this program changes nothing.
func TestRestoreRefuses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.db")
	marked(t, path, "mine").Close()

	bad := filepath.Join(dir, "bad.db")
	marked(t, bad, "x").Close()
	spoil(t, bad)
	text := filepath.Join(dir, "text.db")
	if err := os.WriteFile(text, []byte(strings.Repeat("no database ", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(dir, "newer.db")
	d := marked(t, newer, "x")
	if _, err := d.Exec("PRAGMA user_version = 9999"); err != nil {
		t.Fatal(err)
	}
	d.Close()

	before, _ := os.ReadDir(dir)
	for _, from := range []string{bad, text, empty, newer, filepath.Join(dir, "none.db")} {
		if _, _, err := Restore(path, from, restoreDay); err == nil {
			t.Errorf("%s: taken", from)
		}
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Errorf("left %v, before %v", after, before)
	}
	if got := markOf(t, path); got != "mine" {
		t.Errorf("database %q", got)
	}
	if _, _, err := Restore(path, bad, restoreDay); !errors.Is(err, ErrDamaged) {
		t.Errorf("damaged: %v", err)
	}
}

// What was at work when a copy was made has ended since, one way or another: a
// repair at the next start would move music nobody asked it to.
func TestRestoreHoldsOpenChanges(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "copy.db")
	d := marked(t, from, "x")
	for _, state := range []string{"running", "reverting", "applied", "planned"} {
		if _, err := d.Exec("INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', ?1, ?1, ?1, 0)", state); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"waiting", "running", "held"} {
		if _, err := d.Exec("INSERT INTO downloads (plugin, ref, artist, title, barcode, tracks, url, quality, state, note, done, total, release_quality, folder, created, ended) VALUES ('', '', '', ?1, '', 0, '', '', ?1, '', 0, 0, '', '', 0, 0)", state); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()

	path := filepath.Join(dir, "kontor.db")
	if _, _, err := Restore(path, from, restoreDay); err != nil {
		t.Fatal(err)
	}
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if n := rowsOf(t, d, "meta WHERE name = '"+MetaResting+"'"); n != 1 {
		t.Error("the program may take in albums by itself")
	}
	if n := rowsOf(t, d, "downloads WHERE state = 'paused' AND title IN ('waiting', 'running') OR state = 'held'"); n != 3 {
		t.Error("downloads go on by themselves")
	}
	for title, want := range map[string]string{"running": "stuck", "reverting": "stuck", "applied": "applied", "planned": "planned"} {
		var state, note string
		if err := d.QueryRow("SELECT state, note FROM changes WHERE title = ?", title).Scan(&state, &note); err != nil || state != want || (note != "") != (want == "stuck") {
			t.Errorf("%s: %q %q %v, want %s", title, state, note, err, want)
		}
	}
}

// Two within a second: the second ends without a loss.
func TestRestoreTwiceAtOnce(t *testing.T) {
	dir := t.TempDir()
	path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
	marked(t, path, "mine").Close()
	marked(t, from, "copy").Close()
	kept, _, err := Restore(path, from, restoreDay)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Restore(path, from, restoreDay); err == nil {
		t.Error("no error")
	}
	if got := markOf(t, kept); got != "mine" {
		t.Errorf("kept %q", got)
	}
}

// A folder that cannot be read hides no copy of another.
func TestCopiesOneFolderBroken(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, copyPrefix+"2026-12-20"+copyExt)
	if err := os.WriteFile(good, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if copies, err := Copies(good, dir); err == nil || len(copies) != 1 {
		t.Errorf("%v %v", copies, err)
	}
}

// Without a database there is nothing to keep.
func TestRestoreIntoNothing(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "copy.db")
	marked(t, from, "x").Close()

	path := filepath.Join(dir, "kontor.db")
	if kept, _, err := Restore(path, from, restoreDay); err != nil || kept != "" {
		t.Fatal(kept, err)
	}
	if got := markOf(t, path); got != "x" {
		t.Errorf("restored %q", got)
	}
}

// The second folder gets each day's copy, checked, and the last keepDays stay.
// One that is not there is not made.
func TestMirror(t *testing.T) {
	d := marked(t, filepath.Join(t.TempDir(), "kontor.db"), "x")
	dir, to := t.TempDir(), t.TempDir()
	for day := range keepDays + 2 {
		now := restoreDay.AddDate(0, 0, day)
		for range 2 {
			if err := errors.Join(Backup(d, dir, now), Mirror(dir, to, now)); err != nil {
				t.Fatal(err)
			}
		}
	}
	copies, err := Copies(dir, to, filepath.Join(dir, "none"))
	if err != nil || len(copies) != 2*keepDays {
		t.Fatalf("%d copies %v", len(copies), err)
	}
	if left, _ := os.ReadDir(to); len(left) != keepDays+1 || !exists(filepath.Join(to, mirrorMark)) {
		t.Errorf("left %v", left)
	}

	missing := filepath.Join(to, "disk")
	now := restoreDay.AddDate(0, 0, keepDays+1)
	if err := Mirror(dir, missing, now); err == nil || exists(missing) {
		t.Error("made a folder on a disk that is not there:", err)
	}

	spoil(t, filepath.Join(dir, copyPrefix+now.Format(copyDay)+copyExt))
	other := t.TempDir()
	if err := Mirror(dir, other, now); !errors.Is(err, ErrDamaged) {
		t.Errorf("a damaged copy: %v", err)
	}
	if left, _ := os.ReadDir(other); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// The second folder is marked at the first copy. Without the mark it is likely
// the mount point of a disk that is not mounted: it gets no copy.
func TestMirrorUnmounted(t *testing.T) {
	d := marked(t, filepath.Join(t.TempDir(), "kontor.db"), "x")
	dir, root := t.TempDir(), t.TempDir()
	to := filepath.Join(root, "disk")
	mirror := func(to string, day int) error {
		now := restoreDay.AddDate(0, 0, day)
		return errors.Join(Backup(d, dir, now), Mirror(dir, to, now))
	}
	if err := errors.Join(os.Mkdir(to, 0o755), mirror(to, 0)); err != nil {
		t.Fatal(err)
	}

	// Unmounted: an empty folder is left at its place.
	if err := errors.Join(os.Rename(to, to+".away"), os.Mkdir(to, 0o755)); err != nil {
		t.Fatal(err)
	}
	for day := range 2 {
		if err := mirror(to, day+1); err == nil {
			t.Error("copied into the mount point")
		}
	}
	if left, _ := os.ReadDir(to); len(left) != 0 {
		t.Errorf("left %v", left)
	}

	// The owner says the folder is right, or names another one.
	if err := errors.Join(os.WriteFile(filepath.Join(to, ".kontor-copies"), nil, 0o600), mirror(to, 3)); err != nil {
		t.Errorf("marked by hand: %v", err)
	}
	other := filepath.Join(root, "other")
	if err := errors.Join(os.Mkdir(other, 0o755), mirror(other, 4)); err != nil {
		t.Errorf("another folder: %v", err)
	}
}

// A mark laid in the empty mount point does not count once the disk has its
// own; one laid by hand that cannot be written is taken as it is.
func TestMirrorMarkOfPlace(t *testing.T) {
	root := t.TempDir()
	dir, to, disk := filepath.Join(root, "backups"), filepath.Join(root, "to"), filepath.Join(root, "disk")
	if err := errors.Join(os.Mkdir(to, 0o755), os.Mkdir(disk, 0o755)); err != nil {
		t.Fatal(err)
	}
	d := marked(t, filepath.Join(root, "kontor.db"), "x")
	day := 0
	copied := func() error {
		day++
		now := restoreDay.AddDate(0, 0, day)
		if err := Backup(d, dir, now); err != nil {
			t.Fatal(err)
		}
		return Mirror(dir, to, now)
	}
	swap := func(in, out string) {
		t.Helper()
		if err := errors.Join(os.Rename(to, filepath.Join(root, out)), os.Rename(filepath.Join(root, in), to)); err != nil {
			t.Fatal(err)
		}
	}

	if err := copied(); err != nil { // into the mount point
		t.Fatal(err)
	}
	swap("disk", "point")
	if err := copied(); !errors.Is(err, ErrUnmarked) {
		t.Errorf("disk without a mark: %v", err)
	}
	if err := os.WriteFile(filepath.Join(to, mirrorMark), nil, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := copied(); err != nil {
		t.Errorf("marked by hand: %v", err)
	}
	swap("point", "disk")
	if err := copied(); !errors.Is(err, ErrUnmarked) {
		t.Errorf("mount point, marked before: %v", err)
	}
}

// The mark of a folder is known still after another was the second one.
func TestMirrorBackToFirst(t *testing.T) {
	root := t.TempDir()
	dir, a, b := filepath.Join(root, "backups"), filepath.Join(root, "a"), filepath.Join(root, "b")
	d := marked(t, filepath.Join(root, "kontor.db"), "x")
	if err := errors.Join(os.Mkdir(a, 0o755), os.Mkdir(b, 0o755), Backup(d, dir, restoreDay),
		Mirror(dir, a, restoreDay), Mirror(dir, b, restoreDay), os.Remove(filepath.Join(a, mirrorMark))); err != nil {
		t.Fatal(err)
	}
	if err := Mirror(dir, a, restoreDay); !errors.Is(err, ErrUnmarked) {
		t.Errorf("back to the first, not mounted: %v", err)
	}
}

// A mark laid by hand counts though its value could not be noted; a note that
// cannot be read is told, not taken for a folder that is new.
func TestMirrorNoteFails(t *testing.T) {
	root := t.TempDir()
	dir, to := filepath.Join(root, "backups"), filepath.Join(root, "to")
	mark, note := filepath.Join(to, mirrorMark), filepath.Join(dir, mirrorNote)
	d := marked(t, filepath.Join(root, "kontor.db"), "x")
	if err := errors.Join(os.Mkdir(to, 0o755), Backup(d, dir, restoreDay), Mirror(dir, to, restoreDay)); err != nil {
		t.Fatal(err)
	}

	// A folder in the way of the note stands for a full disk.
	if err := errors.Join(os.WriteFile(mark, []byte("\n"), 0o600), os.Mkdir(note+partExt, 0o755)); err != nil {
		t.Fatal(err)
	}
	if err := Mirror(dir, to, restoreDay); err == nil {
		t.Error("the note was not written, and nobody said so")
	}
	if err := errors.Join(os.Remove(note+partExt), Mirror(dir, to, restoreDay)); err != nil {
		t.Errorf("after a note that failed: %v", err)
	}

	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{"{", ""} {
		if err := os.WriteFile(note, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Mirror(dir, to, restoreDay); err == nil || exists(mark) {
			t.Errorf("a broken note %q: %v", broken, err)
		}
	}
}
