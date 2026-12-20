package db

import (
	"database/sql"
	"path/filepath"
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
