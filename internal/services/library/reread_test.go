package library_test

import (
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// What MusicBrainz was found to say otherwise stays when an album is read
// again though it is the same (Z-03): after a migration marked a file (0055
// sets changed = 0), or since a file of it cannot be read.
func TestRereadKeepsRevised(t *testing.T) {
	const release, other = "11111111-2222-3333-4444-555555555555", "99999999-2222-3333-4444-555555555555"
	w := newWorld(t)
	for _, folder := range []string{"A/Words", "A/Broken", "A/Another"} {
		w.audio(t, folder+"/1.flac", model.Tags{"ALBUM": {folder}, "ALBUMARTIST": {"A"}, "MUSICBRAINZ_ALBUMID": {release}})
	}
	for name, text := range map[string]string{"A/Words/1.lrc": "[00:01.00]la", "A/Broken/2.flac": "no music"} {
		if err := os.WriteFile(w.path(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.scan(t, library.Result{Albums: 3, Read: 3})
	if _, err := w.db.Exec("INSERT INTO revised (folder, asked, due, changes) SELECT folder, 1, 2, '[]' FROM albums"); err != nil {
		t.Fatal(err)
	}

	// The third album is of another release now, in a file of the same size.
	w.audio(t, "A/Another/1.flac", model.Tags{"ALBUM": {"A/Another"}, "ALBUMARTIST": {"A"}, "MUSICBRAINZ_ALBUMID": {other}})
	if _, err := w.db.Exec("UPDATE files SET changed = 0 WHERE name LIKE '%.lrc' OR folder = 'A/Another'"); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 3, Read: 3})

	for folder, want := range map[string]int{"A/Words": 1, "A/Broken": 1, "A/Another": 0} {
		var got int
		if err := w.db.QueryRow("SELECT count(*) FROM revised WHERE folder = ?", folder).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: %d revised, want %d", folder, got, want)
		}
	}
}
