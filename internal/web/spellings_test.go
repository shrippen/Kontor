package web_test

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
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
	care := albumCareOf(t, d, lib, folders)
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	care.UseRuns(repos.NewChanges(d), runs)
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
	w := manyWorld{server: server, albums: albums, lib: lib, care: care, dir: dir}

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
	preview := w.stage(t, albumcare.StagePlanned)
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

// A name only MusicBrainz has is offered with a choice of its own; two artists
// under one name are pointed out; another spelling typed beats the choice.
func TestSpellingsOffered(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	dir := folders[model.RootLibrary]
	album := func(folder, artist, id string) {
		testkit.Audio(t, filepath.Join(dir, folder, "1.flac"), model.Tags{"ALBUM": {filepath.Base(folder)}, "ALBUMARTIST": {artist},
			"ARTIST": {artist}, "MUSICBRAINZ_ARTISTID": {id}, "MUSICBRAINZ_ALBUMARTISTID": {id}, "TITLE": {"One"}})
	}
	album("a/Fog", "久石譲", "joe")
	album("b/Rain", "久石 譲", "joe")
	album("c/Snow", "Ann Lee", "one")
	album("d/Hail", "ann lee", "two")
	album("e/Sun", "Die Ärzte", "ae")
	album("f/Ice", "Die Ärzte", "ae")
	album("g/Dew", "die ärzte", "ae")

	release, err := wrkit.ParseRelease([]byte(`{"id":"fog","artist-credit":[{"name":"久石譲","artist":{"id":"joe","name":"久石譲",
		"aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}],"media":[{"tracks":[{"position":1,"title":"One"},{"position":2,"title":"Two","artist-credit":[{"name":"Die Ärzte","artist":{"id":"ae",
		"name":"Die Ärzte","aliases":[{"locale":"en","primary":true,"name":"The Doctors"}]}}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	answers := repos.NewAnswers(d)
	if err := answers.Set(model.AnswersRelease, "fog", string(kept), time.Now()); err != nil {
		t.Fatal(err)
	}

	albums := repos.NewAlbums(d)
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	lib.UseReleases(oneRelease(release), settings.DefaultArtistLanguage(), plan.TagRules{})
	lib.UseAnswers(answers)
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	care.UseRuns(repos.NewChanges(d), runs)
	work(t, runs)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	until(t, queues[in].Serving)

	var page string
	until(t, func() bool {
		_, page = get(t, server, "/wartung/schreibweisen", "de")
		return strings.Contains(page, "3 Gruppen")
	})
	inOrder(t, page, `value="Joe Hisaishi" checked`, "von MusicBrainz")
	if !strings.Contains(page, `value="Die Ärzte" checked`) || strings.Contains(page, "The Doctors") {
		t.Errorf("a Latin name:\n%s", page)
	}
	if strings.Count(page, "verschiedene Künstler bei MusicBrainz") != 1 {
		t.Errorf("two artists under one name:\n%s", page)
	}

	form := url.Values{"art": {"artist"}, "name": {"Ann Lee", "ann lee"}, "gueltig": {"Ann Lee"}, "andere": {"Anne Lee"}}
	postLocation(t, server, "/wartung/schreibweisen", form)
	w := manyWorld{server: server, albums: albums, lib: lib, care: care, dir: dir}
	inOrder(t, w.stage(t, albumcare.StagePlanned), "ALBUMARTIST", "Ann Lee", "Anne Lee")
}
