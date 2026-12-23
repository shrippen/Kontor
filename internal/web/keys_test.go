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

// The pages hold what keys.js looks for: the albums, the releases to choose
// from, the box to tick and the button for the preview.
func TestKeysTargets(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Bo/Sea", Artist: "Bo", Title: "Sea", Tracks: 2}}}); err != nil {
		t.Fatal(err)
	}
	found := model.Found{Folder: "preview/Fog", Candidates: []model.Candidate{{ReleaseID: "rel-9", Title: "Fog", Artist: "Bo", Tracks: 3, Match: 97}}}
	if err := repos.NewMatches(d).Set(found); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/Fog", ".flac", 1) // just written: no pass searches it
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	for path, wants := range map[string][]string{
		"/eingang":                  {`<tr data-item="preview/Fog"`, `<select class="select" name="release"`, `name="pick"`, "data-preview"},
		"/bibliothek":               {"<a data-item", `type="search"`},
		"/bibliothek?ansicht=liste": {"<a data-item"},
	} {
		_, page := get(t, server, path, "de")
		for _, want := range append(wants, "/static/keys.js") {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}
