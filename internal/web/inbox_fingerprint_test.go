package web_test

import (
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The page says of a release that only the sound of the files led to it
// (E-16).
func TestInboxFingerprint(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	found := model.Found{Folder: "preview/Sea", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Match: 60, ByFingerprint: true}}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	testkit.Album(t, folders, found.Folder, ".flac", 1)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	for lang, want := range map[string]string{"de": "über den Fingerabdruck gefunden", "en": "found by its fingerprint"} {
		_, body := get(t, server, "/eingang", lang)
		// Once in the row, once in the choice.
		if n := strings.Count(body, want); n != 2 {
			t.Errorf("%s: %q %d times:\n%s", lang, want, n, body)
		}
	}
}
