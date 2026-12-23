package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
)

// Other rules are tried on the library without a change (S-02): what moves,
// what would collide, and why rules do not work.
func TestTryRules(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"<i>A</i>"}, "DATE": {"2001"}}
	entry := model.Entry{Album: model.Album{Folder: "Ann/[2001] Fog", Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	if _, body := get(t, server, "/wartung/regeln", "de"); !strings.Contains(body, "path: $albumartist/[$year] $album/$title") {
		t.Error("the rules in use are missing:", body)
	}
	try := func(text string) string {
		t.Helper()
		code, body := send(t, server.URL, tokens[server], "/wartung/regeln", "", url.Values{"regeln": {text}})
		if code != http.StatusOK {
			t.Fatal(code, body)
		}
		return body
	}
	body := try("paths:\r\n  rules:\r\n    - path: $albumartist/$album/$title\r\n")
	for _, want := range []string{"Heutige Regeln: 1 von 1", "Diese Regeln: 0 von 1", "<span>Fog</span>", "&lt;i&gt;A&lt;_i&gt;.flac", "bleibt"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if body := try("rules: [{path: a/$nonsense}]"); !strings.Contains(body, "So gehen die Regeln nicht") || !strings.Contains(body, "nonsense") {
		t.Error(body)
	}
}

// Rules are tried on a full library within a second: it is a click, not a
// page that is only opened.
func TestSpeedRules(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entry := model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i), Tracks: 12}}
		for n := range 12 {
			entry.Tracks = append(entry.Tracks, model.TrackRow{Name: fmt.Sprintf("%02d.flac", n), Number: n + 1, Track: model.Track{Tags: model.Tags{
				"ALBUM": {fmt.Sprintf("Album %d", i)}, "ALBUMARTIST": {fmt.Sprintf("Artist %d", i%900)}, "TITLE": {"Harbour"}, "DATE": {"2001"}, "LYRICS": {strings.Repeat("la la la\n", 200)}}}})
		}
		entries = append(entries, entry)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))
	form := url.Values{"regeln": {"rules: [{path: '$albumartist/$year $album%aunique{}/$title'}]"}}

	start := time.Now()
	if code, body := send(t, server.URL, tokens[server], "/wartung/regeln", "", form); code != http.StatusOK || !strings.Contains(body, "Diese Regeln: 0 von") {
		t.Error(code, body[:min(len(body), 2000)])
	}
	took := time.Since(start)
	t.Log(took)
	if took > time.Second*raceSlowdown {
		t.Errorf("took %v", took)
	}
}
