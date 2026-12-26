package web_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/drivers/coverart"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A run that was not taken back to the end offers the rest, on its own page.
func TestRunHalfBack(t *testing.T) {
	w := manyAlbums(t)
	w.write(t, w.move(t, url.Values{"wahl": {"1"}}))
	_, page := get(t, w.server, "/durchgang", "de")
	if strings.Contains(page, "nicht zu Ende zurückgenommen") {
		t.Fatalf("nothing was taken back:\n%s", page)
	}

	stands, err := w.moves.OfRun(1)
	if err != nil || len(stands) != 3 {
		t.Fatal(stands, err)
	}
	// As a run does that is stopped after its first album: the newest goes first.
	if code, at := postLocation(t, w.server, fmt.Sprintf("/verlauf/%d/zuruecknehmen", stands[0].ID), url.Values{"confirm": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code, at)
	}
	until(t, func() bool {
		stands, err = w.moves.OfRun(1)
		return err == nil && len(stands) == 2
	})
	// The page of the run that is just over has its own button.
	if _, page = get(t, w.server, "/durchgang", "de"); strings.Contains(page, "nicht zu Ende zurückgenommen") {
		t.Errorf("said twice:\n%s", page)
	}
	// Once the page is about something else, as after a restart, it says so.
	w.send(t, url.Values{"neu.name": {"album"}, "neu.wert": {"Same"}})
	w.stage(t, library.StagePlanned)
	_, page = get(t, w.server, "/durchgang", "de")
	inOrder(t, page, "2 Alben dieses Durchgangs", `action="/durchgang/zurueck"`, `name="durchgang" value="1"`)
}

// A way back from the provider with an error asks for no token, and the log
// names the code, short and clean; the page never does.
func TestOIDCProviderError(t *testing.T) {
	server, _ := withProvider(t, "ann-7")
	var seen []*url.URL
	client := browser(t, &seen)
	client.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		seen = append(seen, req.URL)
		if req.URL.Path == "/anmelden/oidc/zurueck" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	follow(t, client, server.URL+"/anmelden/oidc")
	back := seen[len(seen)-1]

	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	q := url.Values{"state": {back.Query().Get("state")}, "error": {"access_denied\x1b\n" + strings.Repeat("z", 200)}}
	res, body := follow(t, client, server.URL+"/anmelden/oidc/zurueck?"+q.Encode())
	if res.StatusCode != http.StatusBadGateway || strings.Contains(body, "access_denied") {
		t.Errorf("%d\n%s", res.StatusCode, body)
	}
	got := log.String()
	if !strings.Contains(got, "access_denied") || strings.Contains(got, "invalid_grant") ||
		strings.Contains(got, `\x1b`) || strings.Contains(got, `\n z`) || strings.Contains(got, strings.Repeat("z", 100)) {
		t.Errorf("log: %s", got)
	}
}

// Deezer asked and without a cover: the page says so and offers it no more.
func TestCoverDeezerNone(t *testing.T) {
	sources := &services{down: true, deezer: coverart.Album{}}
	server, _, write := pictureSite(t, sources, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann", "Fog", "1.flac"), model.Tags{"ISRC": {pictureISRC}}, nil)
	})
	write()

	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	settled(t, server, coverAt)
	sent(t, server, "/albumcover-deezer/Ann/Fog", nil)
	body := settled(t, server, coverAt)
	if len(sources.deezered) != 1 {
		t.Fatalf("asked %q", sources.deezered)
	}
	if !strings.Contains(body, "Bei Deezer gibt es kein Cover") || strings.Contains(body, "albumcover-deezer") || strings.Contains(body, "frag Deezer") {
		t.Errorf("no word of Deezer:\n%s", body)
	}
}

// A picture that is there is named as the preview names its place.
func TestPortraitNamed(t *testing.T) {
	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Soundtracks", "Fog", "1.flac"), model.Tags{}, nil)
		if err := os.WriteFile(filepath.Join(folders[model.RootArtists], "Ann.png"), square(t, 4), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	write()
	sent(t, server, portraitAt+"/suchen", nil)
	body := settled(t, server, portraitAt)
	if strings.Contains(body, "artists:Ann.png") || !strings.Contains(body, "Künstlerbilder/Ann.png") {
		t.Errorf("named:\n%s", body)
	}
}

// What a form said once does not go with to the next page of a list.
func TestPagerForgets(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	var entries []model.Entry
	for i := range 60 {
		entry := model.Entry{Plain: model.Plain{Convert: 1}, Others: []model.File{{Name: "01.txt"}},
			Lyrics: []model.LyricFile{{Name: "01.txt", Text: "words", Clear: true}}, Tracks: []model.TrackRow{{Name: "01.flac"}}}
		entry.Album.Folder, entry.Album.Title = "Ann/"+string(rune('A'+i/26))+string(rune('a'+i%26)), "Sea"
		entries = append(entries, entry)
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	_, body := get(t, server, "/wartung/liedtexte?nichts=", "de")
	if !strings.Contains(body, "seite=1") || strings.Contains(body, "nichts=&") {
		t.Errorf("the pager keeps what was said once:\n%s", body)
	}
}

// "Nothing changed" is said once, not on the next page of the spellings.
func TestSpellingsPagerForgets(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	var entries []model.Entry
	for i := range 50 {
		name := fmt.Sprintf("Band %d", i/2)
		if i%2 == 1 {
			name = strings.ToUpper(name)
		}
		entry := model.Entry{Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: model.Tags{"ALBUMARTIST": {name}}}}}}
		entry.Album.Folder, entry.Album.Artist = fmt.Sprintf("x/%d", i), name
		entries = append(entries, entry)
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	_, body := get(t, server, "/wartung/schreibweisen?art=artist&gleich=", "de")
	if !strings.Contains(body, "seite=1") || strings.Contains(body, "gleich=&") {
		t.Errorf("the pager keeps what was said once:\n%s", body)
	}
}
