package main

import (
	"context"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
)

// sureRelease is the release makeSure gives each folder.
const sureRelease = "11111111-2222-3333-4444-555555555555"

// An album whose release lies in the library under another folder is not
// imported by auto: it waits, and says why (E-10).
func TestImportSureExisting(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})
	err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: "Else/Where", ReleaseID: sureRelease, Tracks: 2}}})
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of an album that is in the library, want 0", n)
	}
	if p := stored(t, matches)["auto/new album"].Problem; !strings.Contains(p.String(), "Else/Where") {
		t.Errorf("problem %q, want the folder it lies in", p)
	}

	results, err := a.inbox.Results()
	if err != nil || len(results) != 1 {
		t.Fatalf("results %d %v", len(results), err)
	}
	there := results[0].There
	if there == nil || there.Folder != "Else/Where" || there.Old.Tracks != 0 || there.New.Tracks != 2 || there.New.Codec != "flac" {
		t.Errorf("comparison %+v", there)
	}
}

// A folder whose target folder is taken in the library does not import,
// as before; it shows the album that is there with both sounds (E-10).
func TestImportSureTaken(t *testing.T) {
	a, _, matches := autoApp(t, "auto/a", "auto/b")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/a": 100})
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}

	// The album a imported was another release: only the folder is the same.
	if _, err := a.db.Exec("UPDATE albums SET release_id = 'other', title = 'Other'"); err != nil {
		t.Fatal(err)
	}
	makeSure(t, matches, map[string]float64{"auto/b": 100})
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}

	b := stored(t, matches)["auto/b"]
	if !strings.Contains(b.Problem.String(), "the library has this folder already") || b.Existing == "" {
		t.Errorf("auto/b: problem %q, existing %q", b.Problem, b.Existing)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1 (auto/a only)", n)
	}
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	theres := map[string]*inbox.There{}
	for _, r := range results {
		theres[r.Folder] = r.There
	}
	if theres["auto/a"] != nil {
		t.Errorf("auto/a, imported, compares with %+v", theres["auto/a"])
	}
	there := theres["auto/b"]
	if there == nil {
		t.Fatal("auto/b shows no comparison")
	}
	if there.Folder != b.Existing || there.Old.Tracks != 2 || there.New.Tracks != 2 {
		t.Errorf("auto/b comparison %+v", there)
	}
}

// An album of the same names is there as another edition or without an ID:
// the folder waits, and the page compares both (E-10, Z-05).
func TestImportSureNamed(t *testing.T) {
	for _, release := range []string{"", "22222222-2222-3333-4444-555555555555"} {
		a, _, matches := autoApp(t, "auto/new album")
		later := searchAll(t, a)
		f := stored(t, matches)["auto/new album"]
		f.Candidates = []model.Candidate{{ReleaseID: sureRelease, Match: 100, Artist: "Test Duo", Title: "Night Ferry"}}
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
		err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: "Else/Where", Artist: "Test duo", Title: "Night ferry", ReleaseID: release, Codec: "mp3", Tracks: 2}}})
		if err != nil {
			t.Fatal(err)
		}

		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
		if n := carried(t, a); n != 0 {
			t.Errorf("%q: %d imports, want 0", release, n)
		}
		if p := stored(t, matches)["auto/new album"].Problem; !strings.Contains(p.String(), "Else/Where") {
			t.Errorf("%q: problem %q, want the folder it lies in", release, p)
		}
		results, err := a.inbox.Results()
		if err != nil || len(results) != 1 {
			t.Fatalf("results %d %v", len(results), err)
		}
		if there := results[0].There; there == nil || there.Folder != "Else/Where" || there.Release != sureRelease || !there.Twice() || there.Lacks() {
			t.Errorf("%q: comparison %+v", release, there)
		}
	}
}

// Nor does one the library has under the other name of its artist.
func TestImportSureOtherName(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	f := stored(t, matches)["auto/new album"]
	f.Candidates = []model.Candidate{{ReleaseID: sureRelease, Match: 100, Artist: "久石譲", OtherArtist: "Joe Hisaishi", Title: "Piano"}}
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
	err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: "Else/Where", Artist: "Joe Hisaishi", Title: "Piano", ReleaseID: "old"}}})
	if err != nil {
		t.Fatal(err)
	}

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n, p := carried(t, a), stored(t, matches)["auto/new album"].Problem; n != 0 || !strings.Contains(p.String(), "Else/Where") {
		t.Errorf("%d imports, problem %q", n, p)
	}
}

// Without an album in the library a search keeps the sound of the folder
// and nothing is compared (E-10).
func TestSearchNoThere(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	searchAll(t, a)

	if got := stored(t, matches)["auto/new album"].Sound; got.Tracks != 2 || got.Codec != "flac" {
		t.Errorf("sound %+v, want 2 flac tracks", got)
	}
	results, err := a.inbox.Results()
	if err != nil || len(results) != 1 || results[0].There != nil {
		t.Errorf("results %+v %v, want one without a comparison", results, err)
	}
}

// A preview names the album of the library that holds the release (E-10),
// and nothing when there is none.
func TestPreviewExisting(t *testing.T) {
	a, _, _ := autoApp(t, "preview/new album")
	ctx := context.Background()

	got, err := a.inbox.Preview(ctx, "preview/new album", sureRelease, model.OriginOwner)
	if err != nil || got.Existing != "" {
		t.Fatalf("existing %q %v, want none", got.Existing, err)
	}

	err = repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: "Else/Where", ReleaseID: sureRelease}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err = a.inbox.Preview(ctx, "preview/new album", sureRelease, model.OriginOwner); err != nil || got.Existing != "Else/Where" {
		t.Errorf("existing %q %v, want Else/Where", got.Existing, err)
	}
}
