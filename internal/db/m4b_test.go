package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// A database from before m4b was read lets the folders with one be read
// again; the others keep what is known of their files.
func TestOpenOldM4B(t *testing.T) {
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
	before := slices.IndexFunc(names, func(name string) bool { return filepath.Base(name)[4:] == "_m4b.sql" })
	for _, name := range names[:before] {
		script, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(script)); err != nil {
			t.Fatal(name, err)
		}
	}
	const album = `INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre,
		release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES (%s, '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 0, 0, 0, 0)`
	for _, query := range []string{
		fmt.Sprintf(album, "'A/B'"), fmt.Sprintf(album, "'A/C'"),
		`INSERT INTO files (folder, name, size, changed) VALUES ('A/B', '1.mp3', 1, 5), ('A/B', '2.M4B', 1, 5), ('A/C', 'm4b.flac', 1, 5)`,
		`INSERT INTO matches (folder, changed, files, bytes, searched, candidates, problem) VALUES ('auto/A', 5, 1, 1, 5, '[]', '')`,
		fmt.Sprintf("PRAGMA user_version = %d", before),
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
	for name, want := range map[string]int{"1.mp3": 5, "2.M4B": 0, "m4b.flac": 5} {
		var changed int
		if err := d.QueryRow("SELECT changed FROM files WHERE name = ?", name).Scan(&changed); err != nil || changed != want {
			t.Errorf("%s: %d %v, want %d", name, changed, err, want)
		}
	}
	var early bool
	if err := d.QueryRow("SELECT before_m4b FROM matches").Scan(&early); err != nil || !early {
		t.Errorf("search: %v %v", early, err)
	}
}
