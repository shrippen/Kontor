package db

import (
	"path/filepath"
	"testing"
)

// Albums read before 0062 are judged from their tags.
func TestOpenOldLoudness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0062_loudless.sql")
	whole := `{"REPLAYGAIN_TRACK_GAIN":["1"],"REPLAYGAIN_TRACK_PEAK":["1"],"REPLAYGAIN_ALBUM_GAIN":["1"],"REPLAYGAIN_ALBUM_PEAK":["1"]}`
	r128 := `{"R128_TRACK_GAIN":["1"],"R128_ALBUM_GAIN":["1"]}`
	id := 0
	add := func(folder, name, codec, problem, tags string) {
		id++
		if _, err := old.Exec(`INSERT OR IGNORE INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover, length_ms, tracks, expected, lyrics, problems)
			VALUES (?1, '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 0, 0, 0, 0)`, folder); err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(`INSERT INTO tracks (id, folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem)
			VALUES (?, ?, ?, 0, 0, '', '', 0, ?, 0, 0, 0, 0, 0, ?)`, id, folder, name, codec, problem); err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec("INSERT INTO track_tags (track_id, tags) VALUES (?, ?)", id, tags); err != nil {
			t.Fatal(err)
		}
	}
	add("none", "1.flac", "flac", "", "{}")
	add("half", "1.flac", "flac", "", whole)
	add("half", "2.flac", "flac", "", "{}")
	add("whole", "1.flac", "flac", "", whole)
	add("whole", "2.opus", "opus", "", r128)
	add("opus", "1.opus", "opus", "", whole)
	add("wma", "1.wma", "wma", "", "{}")
	add("broken", "1.flac", "flac", "damaged", "{}")
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var got string
	if err := d.QueryRow("SELECT group_concat(folder, ' ') FROM (SELECT folder FROM loudless ORDER BY folder)").Scan(&got); err != nil || got != "half none opus" {
		t.Errorf("%q, %v", got, err)
	}
}
