package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
)

const (
	testRelease = "11111111-2222-3333-4444-555555555555"
	freeRelease = "99999999-2222-3333-4444-555555555555"
)

// planned waits for the newest preview of a folder and returns its number.
func planned(t *testing.T, a *app, folder string, after int64) int64 {
	t.Helper()
	var id int64
	waitFor(t, "a preview of "+folder, func() bool {
		c, err := a.changes.Planned(folder)
		if err != nil {
			t.Fatal(err)
		}
		id = c.ID
		return id > after
	})
	return id
}

// resultOf is what the inbox page gets for a folder.
func resultOf(t *testing.T, a *app, folder string) inbox.Result {
	t.Helper()
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Folder == folder {
			return r
		}
	}
	t.Fatalf("%s not in the results", folder)
	return inbox.Result{}
}

// A preview plans and imports nothing; the results show the plan, and
// storing that number imports it (A-01, E-02).
func TestPreviewThenStore(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); !errors.Is(err, inbox.ErrReadOnly) {
		t.Errorf("preview before Watch writes: %v, want ErrReadOnly", err)
	}
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	id := planned(t, a, "preview/new album", 0)
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports after a preview", n)
	}
	r := resultOf(t, a, "preview/new album")
	if r.PlanID != id || len(r.Plan) != 3 || len(r.Plan[0].Tags) == 0 {
		t.Errorf("results show change %d with %d steps, want %d with 3 (two tracks, the cover) and tags", r.PlanID, len(r.Plan), id)
	}

	if err := a.inbox.AskStore("preview/new album", id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return done(t, a) == 1 })
	waitFor(t, "the folder gone", gone(t, repos.NewMatches(a.db), "preview/new album"))
	notListed(t, a, "preview/new album")
}

// A bootleg is previewed as it is, then stored: only the mark is written
// (E-03).
func TestBootlegPreviewStore(t *testing.T) {
	a, _, _ := autoApp(t, "bootleg/live")
	searchAll(t, a)
	watching(t, a)

	if err := a.inbox.AskPreview("bootleg/live", "", prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	id := planned(t, a, "bootleg/live", 0)
	if err := a.inbox.AskStore("bootleg/live", id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return done(t, a) == 1 })

	change, err := a.changes.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range change.Steps {
		if filepath.Base(step.From.Rel) == "cover.jpg" || plan.Clearing(step) {
			continue // a side file or an original leaving: no tags
		}
		if want := []string{"bootleg"}; !slices.Equal(step.After[model.TagReleaseStatus], want) || len(step.After) != 1 {
			t.Errorf("%s: tags written %v, want only RELEASESTATUS bootleg", step.From.Rel, step.After)
		}
	}
}

// A release the owner names, as ID or address, is planned although the
// search did not find it.
func TestPreviewFreeID(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	var last int64
	for _, text := range []string{freeRelease, " https://musicbrainz.org/release/" + freeRelease + "/cover-art "} {
		if err := a.inbox.AskPreview("preview/new album", text, prepare.PreviewAdd, ""); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		last = planned(t, a, "preview/new album", last)
	}
}

// Only what the page showed may be stored: the folder's newest preview,
// once, and only what was asked for as a preview.
func TestAskRefused(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album", "preview/other", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80, "preview/other": 80})
	watching(t, a)

	for _, c := range []struct {
		folder, release string
		want            error
	}{
		{"preview/new album", "", inbox.ErrNoRelease},
		{"bootleg/live", testRelease, inbox.ErrBootleg},
		{"preview/gone", testRelease, inbox.ErrNoFolder},
		{"../library/x", "", inbox.ErrNoFolder},
	} {
		if err := a.inbox.AskPreview(c.folder, c.release, prepare.PreviewAdd, ""); !errors.Is(err, c.want) {
			t.Errorf("preview %q as %q: %v, want %v", c.folder, c.release, err, c.want)
		}
	}

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	old := planned(t, a, "preview/new album", 0)
	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	newest := planned(t, a, "preview/new album", old)
	if err := a.inbox.AskPreview("preview/other", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	foreign := planned(t, a, "preview/other", 0)

	for _, c := range []struct {
		folder string
		id     int64
	}{{"preview/new album", old}, {"preview/new album", foreign}, {"preview/new album", 0}, {"preview/new album", newest + 100}, {"preview/gone", newest}} {
		err := a.inbox.AskStore(c.folder, c.id)
		if c.folder == "preview/gone" && !errors.Is(err, inbox.ErrNoFolder) || c.folder != "preview/gone" && !errors.Is(err, inbox.ErrNoPlan) {
			t.Errorf("store %s as change %d: %v, want a refusal", c.folder, c.id, err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of refused asks", n)
	}

	// Once stored, the same number is refused.
	if err := a.inbox.AskStore("preview/new album", newest); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the folder gone", gone(t, matches, "preview/new album"))
	if err := a.inbox.AskStore("preview/new album", newest); !errors.Is(err, inbox.ErrNoFolder) {
		t.Errorf("store twice: %v, want ErrNoFolder", err)
	}
}

// A folder written to after its preview is not imported (E-06); the ask
// after it, for another album, tells that the first was served.
func TestStoreAfterWrite(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	id := planned(t, a, "preview/new album", 0)

	extra := filepath.Join(folders[model.RootInbox], "preview/new album/booklet.pdf")
	if err := os.WriteFile(extra, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.AskStore("preview/new album", id); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.AskPreview("bootleg/live", "", prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	planned(t, a, "bootleg/live", 0)

	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a folder written to since its preview", n)
	}
}

// A preview that fails on the album (an ID MusicBrainz does not know)
// leaves its reason as the folder's problem, and the folder can be
// previewed again; a plan that works lifts the problem.
func TestPreviewProblem(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})

	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	var known atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !known.Load() {
			http.NotFound(w, nil)
			return
		}
		w.Write(release)
	}))
	t.Cleanup(srv.Close)
	withFading(t, a, folders, srv, 1000)
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", freeRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the problem", func() bool { return stored(t, matches)["preview/new album"].Problem.Any() })
	if r := resultOf(t, a, "preview/new album"); !r.Askable || r.PlanID != 0 {
		t.Errorf("askable %v, plan %d after a failed preview, want a form and no plan", r.Askable, r.PlanID)
	}

	known.Store(true)
	if err := a.inbox.AskPreview("preview/new album", freeRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	planned(t, a, "preview/new album", 0)

	// The plan is kept before the problem is lifted: wait for both.
	waitFor(t, "the problem lifted after a plan that works", func() bool {
		return !stored(t, matches)["preview/new album"].Problem.Any()
	})
	if r := resultOf(t, a, "preview/new album"); r.PlanID == 0 || len(r.Plan) == 0 {
		t.Error("no plan shown after the second preview")
	}
}

// A folder searched again after its preview (a search is stored only after
// a write) shows the preview as stale and cannot be stored from it; a new
// preview fixes it.
func TestPreviewStale(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	old := planned(t, a, "preview/new album", 0)
	if r := resultOf(t, a, "preview/new album"); r.Stale {
		t.Fatal("a fresh preview is stale")
	}

	// Only the search's own clock counts, not the files' times.
	f := stored(t, matches)["preview/new album"]
	f.Searched = time.Now().Add(time.Hour)
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
	if r := resultOf(t, a, "preview/new album"); !r.Stale {
		t.Error("a preview older than the search is not stale")
	}
	searchedNow(t, matches)

	// Plans count whole seconds: write in a later one.
	time.Sleep(1100 * time.Millisecond)
	extra := filepath.Join(folders[model.RootInbox], "preview/new album/booklet.pdf")
	if err := os.WriteFile(extra, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(context.Background(), time.Now().Add(2*time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	makeSure(t, matches, map[string]float64{"preview/new album": 80})

	if r := resultOf(t, a, "preview/new album"); !r.Stale {
		t.Error("the preview is not stale after a write")
	}
	if err := a.inbox.AskStore("preview/new album", old); !errors.Is(err, inbox.ErrNoPlan) {
		t.Errorf("store from a stale preview: %v, want ErrNoPlan", err)
	}

	// The next search is as old as the new preview: the pass above ran on a clock ahead.
	searchedNow(t, matches)

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	planned(t, a, "preview/new album", old)
	if r := resultOf(t, a, "preview/new album"); r.Stale {
		t.Error("a new preview is stale")
	}
}

// A folder in auto whose import failed waits for the owner. A preview of
// another release, which lifts the problem, must not let the automatic
// import store the search's release: the folder waits for "Einlagern".
func TestPreviewHoldsAuto(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})
	f := stored(t, matches)["auto/new album"]
	f.Problem = model.FolderProblem{Kind: model.ProblemImport, Text: "library folder taken"}
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
	watching(t, a)

	if err := a.inbox.AskPreview("auto/new album", freeRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	planned(t, a, "auto/new album", 0)
	waitFor(t, "the problem lifted", func() bool { return !stored(t, matches)["auto/new album"].Problem.Any() })
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a folder with the owner's preview waiting", n)
	}
}

// A release that is no ID or no release address is refused at once, not
// lost in the background.
func TestAskBadID(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	for _, text := range []string{"1111111-2222-3333-4444-55555555555x", "nonsense", "https://musicbrainz.org/release-group/" + freeRelease, "../artist/x"} {
		if err := a.inbox.AskPreview("preview/new album", text, prepare.PreviewAdd, ""); !errors.Is(err, inbox.ErrNoRelease) {
			t.Errorf("preview as %q: %v, want ErrNoRelease", text, err)
		}
	}
	for _, text := range []string{freeRelease, "https://musicbrainz.org/release/" + freeRelease + "/cover-art?x=1"} {
		if err := a.inbox.AskPreview("preview/new album", text, prepare.PreviewAdd, ""); err != nil {
			t.Errorf("preview as %q: %v", text, err)
		}
	}
}

// A preview that fails at MusicBrainz (here: an answer that is no release)
// is not tried again; its reason shows as the folder's problem.
func TestPreviewOutsideFails(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("no json")) }))
	t.Cleanup(srv.Close)
	withFading(t, a, folders, srv, 1000)
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", freeRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the problem", func() bool { return stored(t, matches)["preview/new album"].Problem.Any() })
}

// While a preview waits or runs, the row says so, and the old preview
// cannot be stored; once it is done, the row shows the new plan and
// which album it is for.
func TestPreviewComputing(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	open := make(chan struct{})
	asked := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case asked <- struct{}{}:
		default:
		}
		<-open
		w.Write(release)
	}))
	t.Cleanup(srv.Close)
	withFading(t, a, folders, srv, 1000)
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", freeRelease, prepare.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	<-asked
	if r := resultOf(t, a, "preview/new album"); !r.Computing {
		t.Error("a preview that runs is not shown as computing")
	}
	close(open)
	planned(t, a, "preview/new album", 0)
	waitFor(t, "the end of the run", func() bool { return !resultOf(t, a, "preview/new album").Computing })
	if r := resultOf(t, a, "preview/new album"); !strings.Contains(r.Album, "Night Ferry") || !strings.Contains(r.Album, "Test Duo") {
		t.Errorf("the preview is for %q, want the release's album and artist", r.Album)
	}
}
