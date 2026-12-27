package db

import (
	"path/filepath"
	"testing"
)

// The migration for misnamed files has the next scan read the albums again
// (#288). The times of the files stay, so what was measured on them holds: the
// nightly runs forget what does not fit.
func TestOpenOldEndings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0074_misnamed.sql")
	for _, query := range []string{
		"INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES ('A', '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0)",
		"INSERT INTO files (folder, name, size, changed) VALUES ('A', '1.flac', 1, 5)",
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
	for query, want := range map[string]int{
		"SELECT changed FROM files":                      5,
		"SELECT count(*) FROM reread WHERE folder = 'A'": 1,
	} {
		var got int
		if err := d.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %d %v, want %d", query, got, err, want)
		}
	}
}
