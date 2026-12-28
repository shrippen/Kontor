package db

import (
	"path/filepath"
	"testing"
)

// The marks there are get the size and time of their files, from which a rename
// is told; one whose file is gone stays without.
func TestOpenOldMarks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0080_mark_stamps.sql")
	for _, query := range []string{
		"INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES ('A', '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0)",
		"INSERT INTO files (folder, name, size, changed) VALUES ('A', '1.flac', 9, 5)",
		"INSERT INTO track_notes (folder, name, instrumental) VALUES ('A', '1.flac', 1), ('Gone', '1.flac', 1)",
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
	for folder, want := range map[string][2]int{"A": {9, 5}, "Gone": {0, 0}} {
		var got [2]int
		if err := d.QueryRow("SELECT size, changed FROM track_notes WHERE folder = ? AND instrumental = 1", folder).Scan(&got[0], &got[1]); err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", folder, got, err, want)
		}
	}
}
