package web_test

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// even tells every file the same loudness.
type even struct{}

func (even) Measure(context.Context, string) (model.Loudness, error) {
	return model.Loudness{LUFS: -20, Peak: 0.5, Blocks: 4}, nil
}

// loudSite is a library of one album without loudness values, on whose pages
// the owner may compute them.
func loudSite(t *testing.T) (*httptest.Server, *library.Service) {
	t.Helper()
	return loudAlbums(t, "Ann/Fog")
}

// loudAlbums is loudSite with a track of "Fog" in each of these folders.
func loudAlbums(t *testing.T, in ...string) (*httptest.Server, *library.Service) {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	for _, folder := range in {
		testkit.Audio(t, folders[model.RootLibrary]+"/"+folder+"/01.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	}
	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, service, folders)
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	measures, runs := jobs.New(), jobs.New()
	care.UseMeter(even{}, -18, plan.TagRules{}, measures)
	care.UseRuns(repos.NewChanges(d), runs)
	server, pages := serveInbox(t, d, service, folders, nil)

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{}, 3)
	for _, queue := range []*jobs.Queue{measures, runs, queues[pages]} {
		go func() { queue.Serve(ctx); done <- struct{}{} }()
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
	t.Cleanup(func() { stop(); <-done; <-done; <-done })
	return server, service
}

// has fails when a page lacks a text.
func has(t *testing.T, server *httptest.Server, path string, want ...string) {
	t.Helper()
	code, body := get(t, server, path, "de")
	if code != http.StatusOK {
		t.Errorf("%s: %d", path, code)
	}
	for _, text := range want {
		if !strings.Contains(body, text) {
			t.Errorf("%s: no %q", path, text)
		}
	}
}

func loudOver(t *testing.T, lib *library.Service) {
	t.Helper()
	care := albumCares[lib]
	for deadline := time.Now().Add(writesWait); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if run := care.LoudStatus(); !run.Measuring && !run.Writing {
			return
		}
	}
	t.Fatal("the run does not end")
}

// From the finding to the written values: each step is a button.
func TestLoudnessPages(t *testing.T) {
	server, lib := loudSite(t)
	has(t, server, "/wartung?art=loudness", "Lautheit fehlt", `action="/wartung/lautheit"`, "Für alle berechnen")
	has(t, server, "/album/Ann/Fog", "Lautheit berechnen")
	has(t, server, "/wartung/lautheit", "Hier erscheint")

	if code := post(t, server, "/wartung/lautheit", url.Values{"folder": {"Ann/Fog"}}, "same-origin"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	loudOver(t, lib)
	has(t, server, "/wartung/lautheit", "Vorschau bereit", "1 Alben schreiben", `href="/tags/Ann/Fog"`)
	has(t, server, "/tags/Ann/Fog", "REPLAYGAIN_TRACK_GAIN")

	if code := post(t, server, "/wartung/lautheit/schreiben", nil, "same-origin"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	loudOver(t, lib)
	has(t, server, "/wartung/lautheit", "geschrieben: 1", `href="/durchgang"`)
	has(t, server, "/durchgang", "Alle dieses Durchgangs zurücknehmen (1)")
	has(t, server, "/wartung/lautheit/stand", `"running":false`, `"total":1`)
	if _, body := get(t, server, "/wartung", "de"); strings.Contains(body, "Lautheit fehlt") {
		t.Error("still proposed")
	}

	// A form of another site does nothing.
	if code := post(t, server, "/wartung/lautheit", url.Values{"alle": {"1"}}, "cross-site"); code != http.StatusForbidden {
		t.Error("cross-site:", code)
	}
}

// Writing one disc from its own preview is refused, in words of the reader.
func TestLoudnessOneDiscPage(t *testing.T) {
	server, lib := loudAlbums(t, "Ann/Fog/CD1", "Ann/Fog/CD2")
	post(t, server, "/wartung/lautheit", url.Values{"folder": {"Ann/Fog/CD1"}}, "same-origin")
	loudOver(t, lib)

	change := strconv.FormatInt(albumCares[lib].LoudStatus().Albums[0].Change, 10)
	code, at := postLocation(t, server, "/tags-schreiben/Ann/Fog/CD1", url.Values{"change": {change}})
	if code != http.StatusSeeOther {
		t.Fatalf("write: %d %s", code, at)
	}
	for lang, want := range map[string]string{"de": "bekommen alle CDs dieses Albums zusammen", "en": "get its loudness together"} {
		if _, body := get(t, server, at, lang); !strings.Contains(body, want) {
			t.Errorf("%s: no %q", lang, want)
		}
	}
}

// The albums picked in the library are measured at once (L-07).
func TestLoudnessPicked(t *testing.T) {
	server, lib := loudSite(t)
	post(t, server, "/auswahl", url.Values{"album": {"Ann/Fog"}, "wie": {"dazu"}}, "same-origin")
	has(t, server, "/bibliothek", `name="auswahl"`)

	if code := post(t, server, "/wartung/lautheit", url.Values{"auswahl": {"1"}}, "same-origin"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	loudOver(t, lib)
	has(t, server, "/wartung/lautheit", "Vorschau bereit", "1 Alben schreiben")
}

// Without ffmpeg nothing is offered, and the page says why.
func TestLoudnessOff(t *testing.T) {
	server := site(t)
	if _, body := get(t, server, "/album/Bo/Quiet", "de"); strings.Contains(body, "Lautheit berechnen") {
		t.Error("offered")
	}
	has(t, server, "/wartung/lautheit", "ffmpeg fehlt")
}

// doubled puts this many groups of an album and a sampler into the catalogue.
func doubled(t *testing.T, albums *repos.Albums, groups int) {
	t.Helper()
	var entries []model.Entry
	var found []model.DoubleGroup
	for i := range groups {
		group := model.DoubleGroup{Key: "key" + strconv.Itoa(i)}
		for folder, artist := range map[string]string{fmt.Sprintf("Ann %d/Fog", i): "Ann", fmt.Sprintf("Various Artists/Hits %d", i): "Various Artists"} {
			track := model.TrackRow{Name: "1.flac", Title: "Harbour " + strconv.Itoa(i), Artist: "Ann",
				Track: model.Track{Length: 200 * time.Second, Audio: model.Audio{Codec: "flac", Bitrate: 900}, Tags: model.Tags{}}}
			entries = append(entries, model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: "Fog", Tracks: 1, Codec: "flac"}, Tracks: []model.TrackRow{track}, Loudless: true})
			group.Tracks = append(group.Tracks, model.DoubleTrack{Folder: folder, Name: "1.flac"})
		}
		found = append(found, group)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetDoubles(found); err != nil {
		t.Fatal(err)
	}
}

func TestDoublesPage(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	lib := library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))
	server := serve(t, d, lib)
	has(t, server, "/wartung/doppelte", "Hier erscheinen Titel")
	has(t, server, "/wartung", `href="/wartung/doppelte"`)

	doubled(t, albums, 60)
	has(t, server, "/wartung/doppelte", "Gruppen: 60", "Harbour 0", "Auch auf einem Sampler", "900 kbit/s", "3:20", "FLAC", `href="/wartung/doppelte?ab=50"`)
	has(t, server, "/wartung/doppelte?ab=50", `href="/wartung/doppelte?ab=0"`)

	if code := post(t, server, "/wartung/doppelte/ausblenden", url.Values{"gruppe": {"key0"}}, "same-origin"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	has(t, server, "/wartung/doppelte", "Gruppen: 59")
	if _, body := get(t, server, "/wartung/doppelte", "de"); strings.Contains(body, "Harbour 0<") {
		t.Error("hidden, but shown")
	}

	// What is hidden can be brought back.
	has(t, server, "/wartung/doppelte", `href="/wartung/doppelte?ausgeblendet=1"`, "Ausgeblendet: 1")
	has(t, server, "/wartung/doppelte?ausgeblendet=1", "Harbour 0", "Wieder einblenden", `action="/wartung/doppelte/einblenden"`)
	if code := post(t, server, "/wartung/doppelte/einblenden", url.Values{"gruppe": {"key0"}}, "cross-site"); code != http.StatusForbidden {
		t.Fatal("from elsewhere:", code)
	}
	if code := post(t, server, "/wartung/doppelte/einblenden", url.Values{"gruppe": {"key0"}}, "same-origin"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	has(t, server, "/wartung/doppelte", "Gruppen: 60", "Harbour 0")
}

// The pages of this topic answer within the budget at full size.
func TestSpeedDoubles(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	doubled(t, albums, speedAlbums/2)
	lib := library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))
	care := albumCareOf(t, d, lib, testkit.Folders(t))
	care.UseMeter(even{}, -18, plan.TagRules{}, jobs.New())
	server := serve(t, d, lib)
	for _, path := range []string{"/wartung/doppelte", "/wartung/doppelte?ab=3400", "/wartung?art=loudness"} {
		timed(t, server, path)
	}
}

// A copy right in the music folder is told by its album, not by ".".
func TestDoublesTopFolder(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	track := model.TrackRow{Name: "1.flac", Title: "Gull", Track: model.Track{Length: time.Minute, Audio: model.Audio{Codec: "flac"}, Tags: model.Tags{}}}
	group := model.DoubleGroup{Key: "k"}
	var entries []model.Entry
	for _, folder := range []string{".", "Ann/Fog"} {
		entries = append(entries, model.Entry{Album: model.Album{Folder: folder, Artist: "Ann", Title: "Sea", Tracks: 1, Codec: "flac"}, Tracks: []model.TrackRow{track}, Loudless: true})
		group.Tracks = append(group.Tracks, model.DoubleTrack{Folder: folder, Name: "1.flac"})
	}
	if err := errors.Join(albums.Put(entries), albums.SetDoubles([]model.DoubleGroup{group})); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, server, "/wartung/doppelte", "de")
	body = html.UnescapeString(body)
	for _, part := range []string{`"version":"Sea"`, `data-title="Gull (Sea)"`, `"version":"Ann/Fog"`} {
		if !strings.Contains(body, part) {
			t.Errorf("no %s", part)
		}
	}
}

// The titles two albums share stand in one table with a column for each, also
// if other groups were found between them; albums of the same title are told by
// their folders.
func TestDoublesByAlbum(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	var entries []model.Entry
	for _, folder := range []string{"Ann/Fog", "Ann/Fog (MP3)", "Ann/Sea", "Bob/Hits"} {
		title, _, _ := strings.Cut(path.Base(folder), " (")
		entry := model.Entry{Album: model.Album{Folder: folder, Artist: "Ann", Title: title, Tracks: 2, Codec: "flac"}, Loudless: true}
		for _, name := range []string{"1.flac", "2.flac"} {
			entry.Tracks = append(entry.Tracks, model.TrackRow{Name: name, Title: "Gull " + name, Track: model.Track{Length: time.Minute, Audio: model.Audio{Codec: "flac"}, Tags: model.Tags{}}})
		}
		entries = append(entries, entry)
	}
	pair := func(key, name, one, other string) model.DoubleGroup {
		return model.DoubleGroup{Key: key, Tracks: []model.DoubleTrack{{Folder: one, Name: name}, {Folder: other, Name: name}}}
	}
	groups := []model.DoubleGroup{
		pair("a", "1.flac", "Ann/Fog", "Ann/Fog (MP3)"),
		pair("b", "1.flac", "Ann/Fog", "Ann/Sea"),
		pair("c", "2.flac", "Ann/Fog", "Ann/Fog (MP3)"),
		// Three albums, found between two with the same first and last one.
		{Key: "e", Tracks: []model.DoubleTrack{{Folder: "Ann/Fog", Name: "2.flac"}, {Folder: "Ann/Sea", Name: "2.flac"}, {Folder: "Ann/Fog (MP3)", Name: "2.flac"}}},
		pair("d", "1.flac", "Ann/Fog", "Ann/Sea"),
		// Two files of one album, and of different titles.
		{Key: "f", Tracks: []model.DoubleTrack{{Folder: "Bob/Hits", Name: "1.flac"}, {Folder: "Bob/Hits", Name: "2.flac"}}},
	}
	if err := errors.Join(albums.Put(entries), albums.SetDoubles(groups)); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, "/wartung/doppelte", "de")
	sets := strings.Split(html.UnescapeString(body), `class="double-set"`)[1:]
	if len(sets) != 4 {
		t.Fatalf("%d tables, want 4", len(sets))
	}
	for i, parts := range [][]string{
		{"<th>Fog</th><th>Fog (MP3)</th>", "Gull 1.flac", "Gull 2.flac", `value="a"`, `value="c"`, `data-play="3"`},
		{"<th>Fog</th><th>Fog (MP3)</th><th>Sea</th>", `value="e"`},
		{"<th>Fog</th><th>Sea</th>", `value="b"`, `value="d"`},
		{"<th>Hits</th>", ">Gull 1.flac<", ">1.flac</small>", ">Gull 2.flac · 2.flac</small>"},
	} {
		for _, part := range parts {
			if !strings.Contains(sets[i], part) {
				t.Errorf("table %d lacks %s", i+1, part)
			}
		}
	}
}
