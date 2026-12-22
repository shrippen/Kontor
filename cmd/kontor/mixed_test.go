package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// A folder whose files belong to two albums is not imported by auto, not
// even with a sure match: it waits and names the albums (E-12).
func TestImportSureMixed(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/mixed")
	second := filepath.Join(folders[model.RootInbox], "auto/mixed/track 2.flac")
	testkit.Audio(t, second, model.Tags{model.TagAlbum: {"other album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
		model.TagTitle: {"old title 2"}, model.TagTrack: {"2"}, model.TagDate: {"1999"}})

	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/mixed": 100})
	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a folder with two albums, want 0", n)
	}
	f := stored(t, matches)["auto/mixed"]
	if !strings.Contains(f.Problem, "several albums: old album (1 tracks), other album (1 tracks)") {
		t.Errorf("problem %q, want the albums named", f.Problem)
	}
}
