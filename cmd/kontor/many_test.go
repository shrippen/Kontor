package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
)

// settled waits for the preview of a folder to be done and returns its number.
func settled(t *testing.T, a *app, folder string) int64 {
	t.Helper()
	id := planned(t, a, folder, 0)
	waitFor(t, "the end of the run on "+folder, func() bool { return !resultOf(t, a, folder).Computing })
	return id
}

const secondRelease = "22222222-2222-3333-4444-555555555555"

// bothReleases serves the test release for the first folder and, under
// another title, for the second: two albums cannot share a library folder.
func bothReleases(t *testing.T, a *app, folders files.Folders, matches *repos.Matches) {
	t.Helper()
	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, secondRelease) {
			w.Write([]byte(strings.ReplaceAll(string(release), "Night Ferry", "Day Ferry")))
			return
		}
		w.Write(release)
	}))
	t.Cleanup(srv.Close)
	withFading(t, a, folders, srv, 1000)

	found := stored(t, matches)
	for folder, id := range map[string]string{"preview/one": testRelease, "preview/two": secondRelease} {
		f := found[folder]
		f.Candidates = []model.Candidate{{ReleaseID: id, Match: 80}}
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
}

// Folders are previewed and stored together (E-11): two in preview each
// get their preview, then both are imported.
func TestManyPreviewStore(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/one", "preview/two")
	searchAll(t, a)
	bothReleases(t, a, folders, matches)
	watching(t, a)

	taken, skipped, err := a.inbox.AskPreviews([]string{"preview/one", "preview/two"})
	if err != nil || taken != 2 || skipped != 0 {
		t.Fatalf("previews: taken %d, skipped %d, %v, want 2, 0, nil", taken, skipped, err)
	}
	one := settled(t, a, "preview/one")
	two := settled(t, a, "preview/two")
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports after the previews", n)
	}

	// A preview the owner has is not replaced by the best release.
	if taken, skipped, err = a.inbox.AskPreviews([]string{"preview/one", "preview/two"}); err != nil || taken != 0 || skipped != 2 {
		t.Errorf("previews again: taken %d, skipped %d, %v, want 0, 2, nil", taken, skipped, err)
	}

	taken, skipped, err = a.inbox.AskStores([]inbox.Plan{{Folder: "preview/one", ID: one}, {Folder: "preview/two", ID: two}})
	if err != nil || taken != 2 || skipped != 0 {
		t.Fatalf("stores: taken %d, skipped %d, %v, want 2, 0, nil", taken, skipped, err)
	}
	waitFor(t, "both imports", func() bool { return done(t, a) == 2 })
}

// Of three folders, the one with no preview is skipped; read-only refuses
// all.
func TestManyStoreSkips(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/one", "preview/two", "preview/three")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/three": 80})
	bothReleases(t, a, folders, matches)
	all := []string{"preview/one", "preview/two", "preview/three"}
	if _, _, err := a.inbox.AskStores([]inbox.Plan{{Folder: all[0], ID: 1}}); !errors.Is(err, inbox.ErrReadOnly) {
		t.Errorf("stores before Watch writes: %v, want ErrReadOnly", err)
	}
	if _, _, err := a.inbox.AskPreviews(all); !errors.Is(err, inbox.ErrReadOnly) {
		t.Errorf("previews before Watch writes: %v, want ErrReadOnly", err)
	}
	watching(t, a)

	if taken, _, err := a.inbox.AskPreviews(all[:2]); err != nil || taken != 2 {
		t.Fatalf("previews: taken %d, %v, want 2", taken, err)
	}
	one := settled(t, a, "preview/one")
	two := settled(t, a, "preview/two")

	// A folder named twice counts once; one with no preview is skipped.
	taken, skipped, err := a.inbox.AskStores([]inbox.Plan{{Folder: all[0], ID: one}, {Folder: all[0], ID: one}, {Folder: all[1], ID: two}, {Folder: all[2]}})
	if err != nil || taken != 2 || skipped != 1 {
		t.Fatalf("stores: taken %d, skipped %d, %v, want 2, 1, nil", taken, skipped, err)
	}
	waitFor(t, "two imports", func() bool { return done(t, a) == 2 })
	if n := carried(t, a); n != 2 {
		t.Errorf("%d imports, want 2", n)
	}
}

// A full queue skips the rest of the folders and counts them.
func TestManyQueueFull(t *testing.T) {
	const waiting = 16 // askQueue
	var folders []string
	for i := range waiting + 4 {
		folders = append(folders, fmt.Sprintf("preview/album %02d", i))
	}

	// Only the first folder is on disk; the others are stored searches
	// that Watch drops when it gets to their ask.
	a, dirs, matches := autoApp(t, folders[0])
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{folders[0]: 80})

	// The first preview waits at MusicBrainz, so the others pile up.
	// Stopping Watch aborts the request.
	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case asked <- struct{}{}:
		default:
		}
		<-r.Context().Done()
		w.Write(release)
	}))
	t.Cleanup(srv.Close)
	withFading(t, a, dirs, srv, 1000)
	watching(t, a)

	// After Watch's first pass, which drops searches of folders not on
	// disk: a stored search of none shows when the pass has been.
	if err := matches.Set(model.Found{Folder: "preview/marker"}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, ok := stored(t, matches)["preview/marker"]; !ok {
			break
		}
	}
	for _, f := range folders[1:] {
		found := model.Found{Folder: f, Candidates: []model.Candidate{{ReleaseID: testRelease, Match: 80}}}
		if err := matches.Set(found); err != nil {
			t.Fatal(err)
		}
	}

	if taken, _, err := a.inbox.AskPreviews(folders[:1]); err != nil || taken != 1 {
		t.Fatalf("first preview: taken %d, %v", taken, err)
	}
	<-asked
	taken, skipped, err := a.inbox.AskPreviews(folders[1:])
	if err != nil || taken != waiting || skipped != len(folders)-1-waiting {
		t.Errorf("taken %d, skipped %d, %v, want %d, %d, nil", taken, skipped, err, waiting, len(folders)-1-waiting)
	}
}

// A stale preview is no choice of the owner's: previewing the chosen
// replaces it.
func TestManyPreviewStale(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/one", "preview/two")
	searchAll(t, a)
	bothReleases(t, a, folders, matches)
	watching(t, a)

	if _, _, err := a.inbox.AskPreviews([]string{"preview/one"}); err != nil {
		t.Fatal(err)
	}
	settled(t, a, "preview/one")
	f := stored(t, matches)["preview/one"]
	f.Searched = time.Now().Add(time.Hour)
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}

	if taken, skipped, err := a.inbox.AskPreviews([]string{"preview/one"}); err != nil || taken != 1 || skipped != 0 {
		t.Errorf("preview of a stale one: taken %d, skipped %d, %v, want 1, 0, nil", taken, skipped, err)
	}
}
