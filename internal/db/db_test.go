package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// A database at 0011 gets its later columns and tables; its steps have no
// content.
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

	var contents int
	if err := d.QueryRow("SELECT count(*) FROM contents").Scan(&contents); err != nil || contents != 0 {
		t.Errorf("%d contents %v", contents, err)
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

// openAt makes a database that has the migrations before the named one.
func openAt(t *testing.T, path, migration string) *sql.DB {
	t.Helper()
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	before := slices.Index(names, "migrations/"+migration)
	if before < 0 {
		t.Fatal("no migration " + migration)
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
	return old
}

// A database at 0018 keeps the content of its write steps, byte for byte,
// in a table of its own.
func TestOpenOldContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0019_contents.sql")

	const step = "INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after, content) VALUES (1, ?, 'write', 'library', 'x', 'library', 'x', 's', '{}', '{}', ?)"
	lyrics, picture := "[00:01.00]grüße\n", []byte("\x00\xff\xfe")
	for _, s := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'planned', 1)", nil},
		{step, []any{0, lyrics}}, // as text, as lyrics were stored
		{step, []any{1, picture}},
		{step, []any{2, ""}},
	} {
		if _, err := old.Exec(s.query, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var count int
	if err := d.QueryRow("SELECT count(*) FROM contents").Scan(&count); err != nil || count != 2 {
		t.Errorf("%d contents %v, want 2", count, err)
	}
	for seq, want := range []string{lyrics, string(picture)} {
		var got []byte
		if err := d.QueryRow("SELECT data FROM contents WHERE change_id = 1 AND seq = ?", seq).Scan(&got); err != nil || string(got) != want {
			t.Errorf("step %d: %q %v, want %q", seq, got, err, want)
		}
	}
	if _, err := d.Exec("SELECT content FROM steps"); err == nil {
		t.Error("steps keeps its content column")
	}
}

// A database at 0020 keeps its changes; none of them joins a folder.
func TestOpenOldJoins(t *testing.T) {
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
	before := slices.Index(names, "migrations/0021_joins.sql")
	if before < 0 {
		t.Fatal("no migration 0021_joins.sql")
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

	var joins string
	if err := d.QueryRow("SELECT joins FROM changes WHERE title = 'A'").Scan(&joins); err != nil || joins != "" {
		t.Errorf("joins %q %v, want none", joins, err)
	}
}

// The changes of a database at 0038 belong to the music.
func TestOpenOldLibrary(t *testing.T) {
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
	before := slices.Index(names, "migrations/0039_library.sql")
	if before < 0 {
		t.Fatal("no migration 0039_library.sql")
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
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'applied', 1)",
		"INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'B', 'B/Two', 'running', 1)"} {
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

	var music int
	if err := d.QueryRow("SELECT count(*) FROM changes WHERE library = ''").Scan(&music); err != nil || music != 2 {
		t.Errorf("%d changes of the music %v, want 2", music, err)
	}
}

// A database at 0066 or 0068 loses the stored searches a pass could import from:
// their hits lack names of the artist, or do not say which editions tie. What
// the owner began, or what waits for him, stays.
func TestOpenOldNames(t *testing.T) {
	for _, before := range []int{66, 68} {
		t.Run(strconv.Itoa(before), func(t *testing.T) { openOldNames(t, before) })
	}
}

func openOldNames(t *testing.T, before int) {
	t.Helper()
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
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}

	const hit = `[{"ReleaseID":"r","Artist":"Chopin","OtherArtist":"Fryderyk Chopin"}]`
	row := func(folder, candidates, problem string) string {
		return fmt.Sprintf("INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem) VALUES ('%s', 1, 2, 3, 4, '%s', '%s')", folder, candidates, problem)
	}
	planned := func(folder, origin string) string {
		return fmt.Sprintf("INSERT INTO changes (kind, title, folder, state, created, origin) VALUES ('import', 't', 'A', 'planned', 1, '%s');", origin) +
			fmt.Sprintf("INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after) VALUES (last_insert_rowid(), 0, 'copy', 'inbox', '%s/1.flac', 'library', 'A/1.flac', 's', '{}', '{}')", folder)
	}
	applied := func(folder string) string {
		return strings.Replace(planned(folder, "owner"), "'planned'", "'applied'", 1)
	}
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", before),
		// An old preview, then another album of that name taken in: it counts no more.
		row("auto/again", hit, ""), planned("auto/again", "owner"), applied("auto/again"),
		row("auto/found", hit, ""), row("prepare/found", hit, ""), row("auto/left", hit, "import: left out"), row("auto/previewed", hit, ""),
		row("auto/tried", hit, ""), row("bootleg/b", "null", ""),
		planned("auto/previewed", "owner"), planned("auto/tried", "auto"),
		"INSERT INTO pairings (folder, data) VALUES ('auto/found', '{}')"} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(s, err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var kept string
	if err := d.QueryRow("SELECT group_concat(folder, ' ') FROM (SELECT folder FROM matches ORDER BY folder)").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if want := "auto/left auto/previewed bootleg/b"; kept != want {
		t.Errorf("kept %q, want %q", kept, want)
	}
	var pairings int
	if err := d.QueryRow("SELECT count(*) FROM pairings").Scan(&pairings); err != nil || pairings != 1 {
		t.Errorf("%d pairings %v", pairings, err)
	}
}

// A database at 0076 keeps its history; no import of it has a report (#291).
func TestOpenOldReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0077_import_report.sql")
	if _, err := old.Exec("INSERT INTO changes (kind, title, folder, state, created) VALUES ('import', 'A', 'A/One', 'applied', 1)"); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Reports have a table of their own, whose rows go with their change.
	count := func() (n int) {
		t.Helper()
		if err := d.QueryRow("SELECT count(*) FROM reports").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 0 {
		t.Errorf("%d reports, want none", n)
	}
	for _, statement := range []string{"INSERT INTO reports (change_id, report) VALUES (1, '{}')", "DELETE FROM changes"} {
		if _, err := d.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 0 {
		t.Errorf("%d reports of no change", n)
	}
}

// user_version counts the files, so a number left out would have a file that
// fills it later skipped, and the one after it run twice.
func TestMigrationsHaveNoGap(t *testing.T) {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	for i, name := range names {
		if want := fmt.Sprintf("migrations/%04d_", i+1); !strings.HasPrefix(name, want) {
			t.Fatalf("file %d is %s, want %s...", i+1, name, want)
		}
	}
}

// A database from before 0075 gets the album artists from its tags: those of
// the album, and the names of track artists whose ID is among them.
func TestOpenOldAlbumArtists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0075_discover.sql")

	tags := `{"ALBUMARTIST":["Ann & Bo"],"MUSICBRAINZ_ALBUMARTISTID":["a","b"],"ARTISTS":["Ann","Guest","Bo"],"MUSICBRAINZ_ARTISTID":["a","g","b"]}`
	for _, query := range []string{
		`INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover,
			length_ms, tracks, expected, lyrics, synced, instrumental, bit_depth, problems)
			VALUES ('f', 'Ann & Bo', 't', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0, 0, 0, 0)`,
		`INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem)
			VALUES ('f', '01.flac', 1, 1, '', '', 0, '', 0, 0, 0, 0, 0, '')`,
		`INSERT INTO track_tags (track_id, tags) SELECT id, '` + tags + `' FROM tracks`,
	} {
		if _, err := old.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var got string
	err = d.QueryRow(`SELECT group_concat(artist_id || '=' || name, ', ') FROM
		(SELECT artist_id, name FROM album_artists WHERE folder = 'f' ORDER BY artist_id, name)`).Scan(&got)
	if want := "=Ann, =Ann & Bo, =Bo, a=, b="; err != nil || got != want {
		t.Errorf("%q %v, want %q", got, err, want)
	}
}
