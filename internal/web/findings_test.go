package web_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// The CDs of an album that get one new label stay in their folder: they are one
// album, not two of one name.
func TestManyDiscsStayPut(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for _, disc := range []string{"1", "2"} {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/[2001] Double/CD"+disc, "1.flac"), model.Tags{"ALBUM": {"Double"},
			"ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, "DATE": {"2001"}, "LABEL": {"Old"}, "DISCNUMBER": {disc}})
	}
	unique, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/[$year] $album%aunique{albumartist album,label}/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, unique)
	care := albumCareOf(t, d, lib, folders)
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	care.UseRuns(repos.NewChanges(d), runs)
	work(t, runs)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	until(t, queues[in].Serving)
	until(t, runs.Serving)
	postLocation(t, server, "/auswahl", url.Values{"alle": {"dazu"}})

	w := manyWorld{server: server, lib: lib, care: care}
	w.send(t, url.Values{"a.LABEL": {"New"}})
	preview := w.stage(t, albumcare.StagePlanned)
	if strings.Contains(preview, "anderer Ordner") || strings.Contains(preview, "Ordner. Umziehen") {
		t.Errorf("a folder of its own for a CD:\n%s", preview)
	}
	if strings.Contains(preview, "mit diesem Tag") {
		t.Error("the column of albums speaks of one tag")
	}
}

// Kept names are shown again and can be put back among the groups.
func TestSpellingsUnhide(t *testing.T) {
	w := manyAlbums(t)
	if err := w.albums.SetApart(model.NameGenre, []string{"Hip-Hop", "Hip Hop"}); err != nil {
		t.Fatal(err)
	}
	const at = "/wartung/schreibweisen?art=genre"
	_, body := get(t, w.server, at, "de")
	if !strings.Contains(body, `href="`+at+`&amp;ausgeblendet=1"`) {
		t.Fatalf("no way to the hidden ones:\n%s", body)
	}
	_, body = get(t, w.server, at+"&ausgeblendet=1", "de")
	inOrder(t, body, "Hip Hop", "Hip-Hop", "Wieder einblenden")

	postLocation(t, w.server, "/wartung/schreibweisen", url.Values{"art": {"genre"}, "name": {"Hip Hop", "Hip-Hop"}, "zeigen": {"1"}})
	if apart, err := w.albums.Apart(model.NameGenre); err != nil || len(apart) != 0 {
		t.Errorf("still kept apart: %q %v", apart, err)
	}
}

// A file above the limit gets the answer of one that is no picture.
func TestCoverTooLarge(t *testing.T) {
	server, _, _ := pictureSite(t, &services{}, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann/Fog/1.flac"), model.Tags{}, nil)
	})
	code, at := upload(t, server, "/albumcover-hochladen/Ann/Fog", make([]byte, 21<<20))
	if code != 303 || at != "/albumcover/Ann/Fog?fehler=bild" {
		t.Errorf("%d %q", code, at)
	}
}

// Plain lyrics of which none can be converted leave no button; a yes without
// a tick is answered.
func TestPlainNothingToPick(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	entry := model.Entry{Plain: model.Plain{Spare: 1}, Others: []model.File{{Name: "01.txt"}, {Name: "01.lrc"}},
		Lyrics: []model.LyricFile{{Name: "01.lrc"}, {Name: "01.txt", Text: "words", Clear: true}}, Tracks: []model.TrackRow{{Name: "01.flac"}}}
	entry.Album.Folder, entry.Album.Title = "Ann/Sea", "Sea"
	if err := repos.NewAlbums(d).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	const at = "/wartung/liedtexte"
	if _, body := get(t, server, at, "de"); strings.Contains(body, "btn-accent") {
		t.Errorf("a button with nothing to tick:\n%s", body)
	}
	_, where := postLocation(t, server, at+"?auswahl=1", url.Values{})
	if !strings.HasPrefix(where, at+"?auswahl=1&") {
		t.Fatalf("nothing ticked: %s", where)
	}
	if _, body := get(t, server, at+"?nichts=", "de"); !strings.Contains(body, "Nichts ausgewählt") {
		t.Errorf("nothing ticked, no word:\n%s", body)
	}
}

// A shift that piles lines up at 00:00 says how many; an empty text says why it
// cannot be written.
func TestLyricsPreviewSays(t *testing.T) {
	server, _ := lyricsSite(t)
	const at = "/liedtext/Ann/Sea"
	body := page(t, server, at+"?datei=Harbour.flac")
	form := url.Values{"datei": {"Harbour.flac"}, "stand": {stampOf(t, body)}, "text": {"[00:01.00]a\n[00:03.00]b\n[00:04.50]c"}, "um": {"-10"}}
	if _, got := postBody(t, server, at, form); !strings.Contains(got, "3 Zeilen landen auf 00:00") {
		t.Errorf("shifted:\n%s", got)
	}
	form.Set("um", "")
	form.Set("text", " \n")
	if _, got := postBody(t, server, at, form); !strings.Contains(got, "Der Text ist leer") || strings.Contains(got, "liedtext-speichern") || strings.Contains(got, "Das würde sich ändern") {
		t.Errorf("empty:\n%s", got)
	}
}

// A label of one long line wraps in a list of reasons, as it does in a table.
func TestReasonPillsWrap(t *testing.T) {
	css, err := os.ReadFile("static/kontor.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".reasons .pill") {
		t.Error("a pill in a list of reasons does not wrap")
	}
}

// The album's own list answers a yes without a tick too.
func TestLyricsNothingTicked(t *testing.T) {
	server, _ := lyricsSite(t)
	_, at := postLocation(t, server, "/liedtexte-schreiben/Ann/Sea", url.Values{})
	if _, body := get(t, server, at, "de"); !strings.Contains(body, "Nichts ausgewählt") {
		t.Errorf("%s:\n%s", at, body)
	}
}
