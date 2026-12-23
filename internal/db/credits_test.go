package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// A database at 0028 gets the artist and release group of its albums from
// the tags it holds, without a new scan.
func TestOpenOldCredits(t *testing.T) {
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
	before := slices.Index(names, "migrations/0029_credits.sql")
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
		release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES (?, '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 0, 0, 0, 0)`
	const track = `INSERT INTO tracks (id, folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate,
		bit_depth, pictures, lyrics, problem) VALUES (?, ?, ?, 1, ?, '', '', 0, '', 0, 0, 0, 0, 0, '')`
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := old.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i, tags := range []string{
		`{"MUSICBRAINZ_ALBUMARTISTID":["ann"],"MUSICBRAINZ_RELEASEGROUPID":["fog"]}`,
		`{"MUSICBRAINZ_ALBUMARTISTID":["ann","bo"]}`,
		`{}`,
	} {
		folder := fmt.Sprint(i)
		run(album, folder)
		run(track, 10*i+1, folder, "2.flac", 2) // stored first, but not the first track
		run(track, 10*i+2, folder, "1.flac", 1)
		run("INSERT INTO track_tags VALUES (?, ?)", 10*i+1, `{"MUSICBRAINZ_ALBUMARTISTID":["other"]}`)
		run("INSERT INTO track_tags VALUES (?, ?)", 10*i+2, tags)
	}
	run(album, "without tracks")
	run(fmt.Sprintf("PRAGMA user_version = %d", before))
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for folder, want := range map[string]string{"0": "ann fog", "1": " ", "2": " ", "without tracks": " "} {
		var artist, group string
		if err := d.QueryRow("SELECT artist_id, group_id FROM albums WHERE folder = ?", folder).Scan(&artist, &group); err != nil || artist+" "+group != want {
			t.Errorf("%s: %q %q %v, want %q", folder, artist, group, err, want)
		}
	}
}
