package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// One copy a day, the last keepDays stay, each readable and only the
// owner's.
func TestBackup(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("INSERT INTO meta (name, value) VALUES ('mark', 'x')"); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "backups")
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for day := range keepDays + 2 {
		for hour := range 2 {
			if err := Backup(d, dir, start.AddDate(0, 0, day).Add(time.Duration(hour)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}

	copies, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(copies) != keepDays || filepath.Base(copies[0]) != "kontor-2026-12-03.db" {
		t.Fatalf("copies %v", copies)
	}
	info, err := os.Stat(copies[0])
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", info.Mode(), err)
	}

	again, err := Open(copies[len(copies)-1])
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var mark string
	if err := again.QueryRow("SELECT value FROM meta WHERE name = 'mark'").Scan(&mark); err != nil || mark != "x" {
		t.Errorf("copy: %q %v", mark, err)
	}
}

// The prints and jobs are not in the copy: their tables are there, empty, and
// take no room.
func TestBackupLeavesOutPrints(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO prints (folder, name, size, changed, length_ms, items)
		VALUES ('a', 'b', 1, 1, 1, randomblob(4000000))`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO jobs (queue, seq, kind, key, data) VALUES ('q', 1, 'k', 'a', '{}')"); err != nil {
		t.Fatal(err)
	}
	keepConcerts(t, d)
	dir := t.TempDir()
	day := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	if err := Backup(d, dir, day); err != nil {
		t.Fatal(err)
	}

	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 1 {
		t.Fatalf("files %v", left)
	}
	info, err := os.Stat(left[0])
	if err != nil || info.Size() > 2<<20 || info.Mode().Perm() != 0o600 {
		t.Fatalf("size %d, mode %v: %v", info.Size(), info.Mode(), err)
	}
	again, err := Open(left[0])
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	// A copy put back must not do again what waited then.
	for _, table := range leftOut {
		if n := rowsOf(t, again, table); n != 0 {
			t.Error("in the copy:", table, n)
		}
		if n := rowsOf(t, d, table); n != 1 {
			t.Error("in the database:", table, n)
		}
	}
}

func rowsOf(t *testing.T, d *sql.DB, table string) (n int) {
	t.Helper()
	if err := d.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// keepConcerts gives each table of the concerts one row.
func keepConcerts(t *testing.T, d *sql.DB) {
	t.Helper()
	for _, query := range []string{
		`INSERT INTO concerts (source, artist, id, title, date, time, status, url, venue_id, venue, city, country, fetched)
			VALUES ('ticketmaster', 'a', '1', 't', '2027-01-01', '', '', '', '', 'v', 'c', 'DE', 1)`,
		"INSERT INTO concert_asked (source, artist, asked, ok) VALUES ('ticketmaster', 'a', 1, 1)",
		"INSERT INTO concert_attractions (artist, attraction, asked) VALUES ('a', 'x', 1)",
		"INSERT INTO concert_sources (source, trouble, ran) VALUES ('ticketmaster', '', 1)",
		"INSERT INTO concert_places (id, name, city, asked) VALUES ('p', 'v', 'c', 1)",
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

// Ticketmaster allows keeping its rows for a reasonable time only, so no copy
// holds any. Put back, everything is asked anew; places of MusicBrainz stay.
func TestBackupLeavesOutConcerts(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	keepConcerts(t, d)
	dir := t.TempDir()
	if err := Backup(d, dir, time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	again, err := Open(filepath.Join(dir, "kontor-2026-12-20.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	for table, want := range map[string]int{"concerts": 0, "concert_asked": 0, "concert_attractions": 0, "concert_sources": 0, "concert_places": 1} {
		if n := rowsOf(t, again, table); n != want {
			t.Error("in the copy:", table, n)
		}
	}
}

// A copy that fails leaves nothing behind, and stray parts of copies
// broken off on other days go too; only names with a date count.
func TestBackupLeavesNoParts(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := filepath.Join(t.TempDir(), "backups")
	day := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

	// A folder in place of the copy's part makes VACUUM INTO fail.
	part := filepath.Join(dir, "kontor-2026-12-20.db.part")
	if err := os.MkdirAll(filepath.Join(part, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kontor-2026-12-01.db.part", "kontor-2026-12-01.db.part-journal", "kontor-own-copy.db", "kontor-2099-01-01.db", "notes.part", "kontor-2026-12-01.db-journal"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Backup(d, dir, day); err == nil {
		t.Error("no error")
	}
	if err := os.RemoveAll(part); err != nil {
		t.Fatal(err)
	}
	if err := Backup(d, dir, day); err != nil {
		t.Fatal(err)
	}

	left, _ := os.ReadDir(dir)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"kontor-2026-12-01.db-journal", "kontor-2026-12-20.db", "kontor-2099-01-01.db", "kontor-own-copy.db", "notes.part"}) {
		t.Errorf("left %v", names)
	}
}

// Only the owner may read kontor.db: it will hold the password's hash.
func TestOpenOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{path, path + "-wal"} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", filepath.Base(name), info.Mode(), err)
		}
	}
}

// Just after midnight away from UTC the day's new copy counts already.
func TestBackupAfterMidnight(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := filepath.Join(t.TempDir(), "backups")
	berlin := time.FixedZone("CET", 3600)
	for day := range keepDays + 1 {
		if err := Backup(d, dir, time.Date(2026, 12, 1+day, 0, 30, 0, 0, berlin)); err != nil {
			t.Fatal(err)
		}
	}
	if copies, _ := os.ReadDir(dir); len(copies) != keepDays {
		t.Errorf("%d copies", len(copies))
	}
}

// backups as a link to someone's folder: the folder keeps its rights.
func TestBackupThroughLink(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	shared := t.TempDir()
	if err := os.Chmod(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "backups")
	if err := os.Symlink(shared, link); err != nil {
		t.Fatal(err)
	}

	if err := Backup(d, link, time.Now()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(shared); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("shared folder: %v %v", info.Mode(), err)
	}
	copies, _ := filepath.Glob(filepath.Join(shared, "*.db"))
	if len(copies) != 1 {
		t.Fatalf("copies %v", copies)
	}
	if info, err := os.Stat(copies[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("copy: %v %v", info.Mode(), err)
	}
}

// The part is owner-only from its first byte, not only when finished:
// even a copy that fails leaves a part no one else could read.
func TestPartOwnerOnly(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	d.Close() // the copy fails after the part is made

	part := filepath.Join(t.TempDir(), "kontor-2026-12-20.db"+partExt)
	if err := copyTo(d, part); err == nil {
		t.Fatal("copy from a closed database")
	}
	if info, err := os.Stat(part); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("part: %v %v", info, err)
	}
}

// Newest is the last copy written, not the owner's own files.
func TestNewest(t *testing.T) {
	dir := t.TempDir()
	if at, err := Newest(filepath.Join(dir, "none")); err != nil || !at.IsZero() {
		t.Errorf("no folder: %v %v", at, err)
	}

	want := time.Date(2026, 12, 20, 3, 0, 0, 0, time.Local)
	for name, at := range map[string]time.Time{"kontor-2026-12-19.db": want.AddDate(0, 0, -1), "kontor-2026-12-20.db": want, "own.db": want.AddDate(0, 0, 5)} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if at, err := Newest(dir); err != nil || !at.Equal(want) {
		t.Errorf("newest %v %v, want %v", at, err, want)
	}
}

// Pictures a search found can be searched again, so the copy has neither them
// nor the note of the search. What the owner uploaded stays, and what a
// planned change shows.
func TestBackupLeavesOutFinds(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, query := range []string{
		`INSERT INTO picture_offers (owner, sum, medium, source, note, address, disc, width, height, size, place, added, picture, thumb)
			SELECT 'album:a', column1, 0, column2, '', '', 0, 1, 1, 1, '', 1, randomblob(1000000), x'00'
			FROM (VALUES ('net', 'caa'), ('file', 'folder'), ('own', 'upload'), ('planned', 'deezer'), ('done', 'caa'))`,
		"INSERT INTO picture_looks (owner, looked, missed, left_out) VALUES ('album:a', 1, '', 0)",
		`INSERT INTO changes (id, kind, title, folder, state, created) VALUES (1, 'picture', 't', 'a', 'planned', 1), (2, 'picture', 't', 'a', 'applied', 1)`,
		`INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after)
			VALUES (1, 0, 'write', 'library', 'a/cover.jpg', 'library', 'a/cover.jpg', 'planned', '{}', '{}'),
				(2, 0, 'write', 'library', 'a/cover.jpg', 'library', 'a/cover.jpg', 'done', '{}', '{}')`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := Backup(d, dir, time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	again, err := Open(filepath.Join(dir, "kontor-2026-12-20.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var kept string
	if err := again.QueryRow("SELECT group_concat(sum) FROM (SELECT sum FROM picture_offers ORDER BY sum)").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != "own,planned" {
		t.Error("pictures in the copy:", kept)
	}
	if n := rowsOf(t, again, "picture_looks"); n != 0 {
		t.Error("searches in the copy:", n)
	}
	if n := rowsOf(t, d, "picture_offers"); n != 5 {
		t.Error("in the database:", n)
	}
}
