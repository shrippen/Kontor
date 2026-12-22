package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// A kontor.db made by phase 0 keeps its changes and gets the new catalogue.
func TestOpenPhase0(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrations.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{string(script), "PRAGMA user_version = 1",
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'done', 1)",
		"INSERT INTO albums (folder, artist, title, year, type, release_id, tracks) VALUES ('A/One', 'A', 'One', 1999, '', '', 2)"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var changes, albums int
	if err := d.QueryRow("SELECT count(*) FROM changes").Scan(&changes); err != nil || changes != 1 {
		t.Errorf("changes: %d %v", changes, err)
	}
	if err := d.QueryRow("SELECT count(*) FROM albums WHERE codec = ''").Scan(&albums); err != nil {
		t.Errorf("new catalogue: %v", err)
	}
	if _, err := d.Exec("INSERT INTO files (folder, name, size, changed) VALUES ('x', 'y', 1, 1)"); err == nil {
		t.Error("files accepts a folder that is no album")
	}
}

// Before 0011 no planned change held anything back; one left behind then
// came from the automatic import or an old command, and must not hold
// auto now (changes.origin).
func TestOpenOldPlanned(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0011_origin.sql")
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'planned', 1)",
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'B', 'B/Two', 'applied', 1)"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for title, want := range map[string]string{"A": "auto", "B": "owner"} {
		var got string
		if err := d.QueryRow("SELECT origin FROM changes WHERE title = ?", title).Scan(&got); err != nil || got != want {
			t.Errorf("change %s: origin %q %v, want %q", title, got, err, want)
		}
	}
}

// A database at 0011 gets the content column; its steps keep "" there.
func TestOpenOldSteps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0012_content.sql")
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'applied', 1)",
		"INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after) VALUES (1, 0, 'copy', 'inbox', 'a/1.flac', 'library', 'A/One/1.flac', 's', '{}', '{}')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var content string
	if err := d.QueryRow("SELECT content FROM steps WHERE change_id = 1").Scan(&content); err != nil || content != "" {
		t.Errorf("content %q %v", content, err)
	}
	if _, err := d.Exec("UPDATE steps SET content = 'x'"); err != nil {
		t.Errorf("content column: %v", err)
	}
}

// A database at 0012 loses its stored searches: those made before Missing
// existed would read as complete, so each folder is searched again.
func TestOpenOldMatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0013_research.sql")
	if before < 0 {
		t.Fatal("no migration 0013_research.sql")
	}
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem) VALUES ('auto/A', 1, 2, 3, 4, '[{\"Tracks\":3}]', '')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var n int
	if err := d.QueryRow("SELECT count(*) FROM matches").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d stored searches %v, want none", n, err)
	}
}

// A database at 0013 gets the images column; its steps keep the pictures.
func TestOpenOldImages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0014_images.sql")
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'applied', 1)",
		"INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after) VALUES (1, 0, 'copy', 'inbox', 'a/1.flac', 'library', 'A/One/1.flac', 's', '{}', '{}')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var images string
	if err := d.QueryRow("SELECT images FROM steps WHERE change_id = 1").Scan(&images); err != nil || images != "" {
		t.Errorf("images %q %v", images, err)
	}
	if _, err := d.Exec("UPDATE steps SET images = 'drop'"); err != nil {
		t.Errorf("images column: %v", err)
	}
}

// A database at 0014 keeps its stored searches, so open previews stay
// valid, and gets the index by release and the columns for the
// comparison (E-10).
func TestOpenOldExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0015_existing.sql")
	if before < 0 {
		t.Fatal("no migration 0015_existing.sql")
	}
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem) VALUES ('auto/A', 1, 2, 3, 4, '[]', '')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var n int
	if err := d.QueryRow("SELECT count(*) FROM matches WHERE sound = '' AND existing = ''").Scan(&n); err != nil || n != 1 {
		t.Errorf("%d stored searches without sound %v, want the old one kept: dropping it makes every open preview stale", n, err)
	}
	if _, err := d.Exec("UPDATE matches SET sound = '', existing = ''"); err != nil {
		t.Errorf("columns: %v", err)
	}
	var index string
	if err := d.QueryRow("SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'albums' AND sql LIKE '%release_id%'").Scan(&index); err != nil {
		t.Errorf("no index on albums(release_id): %v", err)
	}
}

// A database at 0015 keeps its changes; none of them replaces a folder.
func TestOpenOldReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0016_replaces.sql")
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'applied', 1)"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var replaces string
	if err := d.QueryRow("SELECT replaces FROM changes WHERE title = 'A'").Scan(&replaces); err != nil || replaces != "" {
		t.Errorf("replaces %q %v, want none", replaces, err)
	}
}

// A database at 0016 keeps its stored searches, so open previews stay
// valid; none of them knows its albums (E-12).
func TestOpenOldAlbums(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0017_albums.sql")
	if before < 0 {
		t.Fatal("no migration 0017_albums.sql")
	}
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		"INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem) VALUES ('auto/A', 1, 2, 3, 4, '[]', '')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var n int
	if err := d.QueryRow("SELECT count(*) FROM matches WHERE albums = ''").Scan(&n); err != nil || n != 1 {
		t.Errorf("%d stored searches without albums %v, want the old one kept", n, err)
	}
}

// A database at 0017 gets the table of kept answers (A-14).
func TestOpenOldAnswers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/0018_answers.sql")
	if before < 0 {
		t.Fatal("no migration 0018_answers.sql")
	}
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	if _, err := old.Exec(fmt.Sprintf("PRAGMA user_version = %d", before)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := d.Exec("INSERT INTO answers (service, request, answer, asked) VALUES ('s', 'r', '', 1)"); err != nil {
		t.Errorf("answers: %v", err)
	}
}
