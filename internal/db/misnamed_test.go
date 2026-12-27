package db

import (
	"path/filepath"
	"testing"
)

// The migration for misnamed files has the next scan read the albums again;
// files that are no tracks keep their time (#288).
func TestOpenOldEndings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0074_misnamed.sql")
	for _, query := range []string{
		"INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES ('A', '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0)",
		"INSERT INTO files (folder, name, size, changed) VALUES ('A', '1.mp3', 1, 5), ('A', 'cover.jpg', 1, 5)",
		"INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem) VALUES ('A', '1.mp3', 0, 0, '', '', 0, '', 0, 0, 0, 0, '', '')",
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
	for name, want := range map[string]int{"1.mp3": 0, "cover.jpg": 5} {
		var changed int
		if err := d.QueryRow("SELECT changed FROM files WHERE name = ?", name).Scan(&changed); err != nil || changed != want {
			t.Errorf("%s: %d %v", name, changed, err)
		}
	}
}
