package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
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

	// With a track lacking, only the title (or length) settles a file.
	for i, title := range []string{"Harbour", "Open Sea"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "preview/new album", fmt.Sprintf("track %d.flac", i+1)), model.Tags{
			model.TagAlbum: {"old album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
			model.TagTitle: {title}, model.TagTrack: {fmt.Sprint(i + 1)},
		})
	}

	found, err := a.inbox.Preview(context.Background(), "preview/new album", lackingRelease, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(found.Change.ID); err != nil {
		t.Fatal(err)
	}

	album := filepath.Join(folders[model.RootLibrary], "Soundtracks/[2018] Night Ferry")
	checkTotal(t, album)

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

// A search stored before Missing existed reads as Missing 0. The album
// still lacks a track: 3 titles for 2 files. It must not import itself;
// the import refuses it and the folder shows why.
func TestImportOldSearchWaits(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	withFading(t, a, folders, lackingServer(t), 1000)
	later := searchAll(t, a)

	f := stored(t, matches)["auto/new album"]
	f.Candidates = []model.Candidate{{ReleaseID: lackingRelease, Tracks: 3, Match: 100}}
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of 2 files for 3 titles, want 0", n)
	}
	if p := stored(t, matches)["auto/new album"].Problem; !strings.Contains(p.String(), "lack") {
		t.Errorf("problem %q, want one that says tracks lack", p)
	}
}

// A release of a CD and a DVD counts its CD only: 2 files of 2 audio
// tracks are whole, and a sure match imports itself and shows as sure.
func TestImportWithDVD(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)

	f := stored(t, matches)["auto/new album"]
	if len(f.Candidates) == 0 || f.Candidates[0].Missing != 0 {
		t.Fatalf("stored %+v, want Missing 0", f.Candidates)
	}
	f.Candidates[0].Match = 100
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Sure {
		t.Errorf("results %+v, want one sure", results)
	}

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1", n)
	}
}

// A folder that lost a file since its search is not imported by the
// automatic import, but the owner may import what is left.
func TestPreviewAutoChecksCount(t *testing.T) {
	a, folders, _ := autoApp(t, "auto/new album")
	if err := os.Remove(filepath.Join(folders[model.RootInbox], "auto/new album/track 2.flac")); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "auto/new album/track 1.flac"), model.Tags{
		model.TagAlbum: {"old album"}, model.TagArtist: {"Old Artist"}, model.TagTitle: {"Harbour"}, model.TagTrack: {"1"},
	})
	withFading(t, a, folders, lackingServer(t), 1000)

	_, err := a.inbox.Preview(context.Background(), "auto/new album", lackingRelease, model.OriginAuto)
	if err == nil || !strings.Contains(err.Error(), "lack") {
		t.Errorf("auto: %v, want an error that says tracks lack", err)
	}
	if _, err := a.inbox.Preview(context.Background(), "auto/new album", lackingRelease, model.OriginOwner); err != nil {
		t.Errorf("owner: %v", err)
	}
}

// checkTotal expects 2 tracks in the folder, each with TRACKTOTAL 3.
func checkTotal(t *testing.T, album string) {
	t.Helper()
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
}
