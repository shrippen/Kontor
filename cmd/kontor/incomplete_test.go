package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

const lackingRelease = "11111111-2222-3333-4444-555555555555"

// lackingServer answers with a release of 3 tracks and a search that
// finds it twice; a folder of 2 files lacks the third (E-09).
func lackingServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := string(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json"))
	third := `{"id": "cccccccc-0004-3333-4444-555555555555", "position": 3, "number": "3", "title": "Fog", "length": 1000,
	  "recording": {"id": "dddddddd-0004-3333-4444-555555555555", "title": "Fog"}}`
	release = strings.Replace(release, `"track-count": 2, "tracks": [`, `"track-count": 3, "tracks": [`+third+`,`, 1)
	search := readFile(t, "../../internal/drivers/musicbrainz/testdata/search.json")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			w.Write(search)
			return
		}
		w.Write([]byte(release))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A folder with 2 of 3 tracks finds its release and says one is missing.
func TestSearchLacking(t *testing.T) {
	a, folders, _ := autoApp(t, "new album")
	withFading(t, a, folders, lackingServer(t), 1000)

	found, err := a.inbox.Search(context.Background(), "new album")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 || found[0].Missing != 1 {
		t.Fatalf("candidates %+v, want Missing 1", found)
	}
}

// An album that lacks a track is never sure, not even at 100 %: in auto
// it waits for the owner (E-09).
func TestImportLackingWaits(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	withFading(t, a, folders, lackingServer(t), 1000)
	later := searchAll(t, a)

	f := stored(t, matches)["auto/new album"]
	if len(f.Candidates) == 0 || f.Candidates[0].Missing != 1 {
		t.Fatalf("stored %+v, want Missing 1", f.Candidates)
	}
	f.Candidates[0].Match = 100
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of an album that lacks a track, want 0", n)
	}
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Sure {
			t.Errorf("%s shown as sure", r.Folder)
		}
	}
}

// The owner's preview of such an album imports it with the tags of the
// whole release, TRACKTOTAL 3; maintenance then reports the track missing.
func TestImportLacking(t *testing.T) {
	a, folders, _ := autoApp(t, "preview/new album")
	withFading(t, a, folders, lackingServer(t), 1000)

	found, err := a.inbox.Preview(context.Background(), "preview/new album", lackingRelease, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(found.Change.ID); err != nil {
		t.Fatal(err)
	}

	album := filepath.Join(folders[model.RootLibrary], "Soundtracks/[2018] Night Ferry")
	entries, err := os.ReadDir(album)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".flac") {
			names = append(names, filepath.Join(album, entry.Name()))
		}
	}
	if len(names) != 2 {
		t.Fatalf("%d tracks in %s, want 2", len(names), album)
	}
	for _, name := range names {
		tags, err := scan.Tags(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := tags[model.TagTrackTotal]; len(got) != 1 || got[0] != "3" {
			t.Errorf("%s: TRACKTOTAL %v, want 3", filepath.Base(name), got)
		}
	}

	if _, err := a.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	hints, err := a.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintTracks {
			return
		}
	}
	t.Errorf("no tracks hint in %v", hints)
}
