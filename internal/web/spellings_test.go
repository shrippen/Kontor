package web_test

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The spellings page: the owner keeps a group apart for good, or merges it
// through the run over many albums (T-04).
func TestSpellings(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	dir := folders[model.RootLibrary]
	album := func(folder, artist, genre string) {
		testkit.Audio(t, filepath.Join(dir, folder, "1.flac"), model.Tags{"ALBUM": {filepath.Base(folder)}, "ALBUMARTIST": {artist},
			"ARTIST": {artist}, "ARTISTSORT": {artist}, "TITLE": {"One"}, "GENRE": {genre}})
	}
	album("Ann Lee/Fog", "Ann Lee", "Hip-Hop")
	album("Ann Lee/Rain", "Ann Lee", "Hip-Hop")
	album("ann lee/Snow", "ann lee", "Hip Hop")

	albums := repos.NewAlbums(d)
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	lib.UseRuns(repos.NewChanges(d), runs)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runs.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	until(t, queues[in].Serving)
	until(t, runs.Serving)
	w := manyWorld{server: server, albums: albums, lib: lib, dir: dir}

	_, page := get(t, server, "/wartung/schreibweisen", "de")
	inOrder(t, page, "1 Gruppe", `value="Ann Lee" checked`, "2 Alben", `value="ann lee"`, "1 Album", "Nicht zusammenführen")

	genres := url.Values{"art": {"genre"}, "name": {"Hip-Hop", "Hip Hop"}, "getrennt": {"1"}}
	postLocation(t, server, "/wartung/schreibweisen", genres)
	if _, page := get(t, server, "/wartung/schreibweisen?art=genre", "de"); strings.Contains(page, "Hip Hop") {
		t.Error("a group kept apart still shows:", page)
	}

	_, at := postLocation(t, server, "/wartung/schreibweisen", url.Values{"art": {"artist"}, "name": {"Ann Lee", "ann lee"}, "gueltig": {"Ann Lee"}})
	if at != "/durchgang" {
		t.Fatal(at)
	}
	preview := w.stage(t, library.StagePlanned)
	inOrder(t, preview, "1 Album wird geändert", "2 bleiben", "anderen Ordner", "ALBUMARTIST", "ann lee", "Ann Lee")
	w.write(t, preview)
	got := []string{w.tag(t, "ann lee/Snow", "ARTIST"), w.tag(t, "ann lee/Snow", "ALBUMARTIST"), w.tag(t, "ann lee/Snow", "ARTISTSORT"), w.tag(t, "ann lee/Snow", "GENRE")}
	if !slices.Equal(got, []string{"Ann Lee", "Ann Lee", "Ann Lee", "Hip Hop"}) {
		t.Errorf("written: %q", got)
	}
	until(t, func() bool {
		_, page := get(t, server, "/wartung/schreibweisen", "de")
		return strings.Contains(page, "Hier erscheinen Namen")
	})
}
