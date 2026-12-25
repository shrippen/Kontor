package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// auto imports a sure album by itself, once; preview and an unsure album
// wait, and an undo stands (E-01). The name has an umlaut: SQLite counts
// letters, not bytes.
func TestImportSure(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/Ärger", "auto/unsure", "preview/other")
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/Ärger": 100, "auto/unsure": 80, "preview/other": 100})

	for range 2 {
		if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "Soundtracks/[2018] Night Ferry/01.02  Test Duo - Open Sea.flac")); err != nil {
		t.Error(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1 (auto/Ärger only)", n)
	}
	notListed(t, a, "auto/Ärger")

	list, err := a.changes.List(1)
	if err != nil || len(list) != 1 {
		t.Fatalf("changes %v %v", list, err)
	}
	if _, err := a.changes.Undo(list[0].ID); err != nil {
		t.Fatal(err)
	}
	later = searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/Ärger": 100})
	importsShown(t, a, map[string]model.ChangeState{"auto/Ärger": model.StateUndone})
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports after the undo, want 1: the undo stands", n)
	}
}

// An album with a preview of the owner's waits in auto: no pass stores it
// by itself. The owner's "Einlagern" makes exactly one import, and a pass
// after it takes nothing more.
func TestImportSureHeldByPreview(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	own, err := a.inbox.Preview(ctx, "auto/new album", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports while the owner's preview waits, want 0", n)
	}

	if err := a.changes.Apply(own.Change.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1 (the owner's)", n)
	}
}

// An import that fails (here: the second album wants the same folder)
// is tried once; the folder shows why and waits for the owner.
func TestImportSureFails(t *testing.T) {
	a, _, matches := autoApp(t, "auto/a", "auto/b")
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/a": 100, "auto/b": 100})

	for range 3 {
		if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	list, err := a.changes.List(100)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > 2 {
		t.Errorf("%d changes stored, want at most 2: a failing album is tried once", len(list))
	}
	if p := stored(t, matches)["auto/b"].Problem; p == "" {
		t.Error("auto/b shows no problem")
	}
}

// An album written to since its search waits for the next search.
func TestImportSureStale(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	ctx := context.Background()
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	extra := filepath.Join(folders[model.RootInbox], "auto/new album/booklet.pdf")
	if err := os.WriteFile(extra, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, time.Now(), inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a folder still being written", n)
	}
}

// autoApp makes albums in these inbox folders and an app whose
// MusicBrainz answers with the test release.
func autoApp(t *testing.T, albums ...string) (*app, files.Folders, *repos.Matches) {
	t.Helper()
	folders := testkit.Folders(t)
	for _, album := range albums {
		testkit.Album(t, folders, album, ".flac", 2)
	}
	config(t, folders, false)
	srv := counting(t, new(int))

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(a.db)
	a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, a.changes, matches, repos.NewAlbums(a.db), rules, a.queue)
	return a, folders, matches
}

// searchAll searches the inbox once the folders are quiet and returns
// that time.
func searchAll(t *testing.T, a *app) time.Time {
	t.Helper()
	later := time.Now().Add(2 * time.Minute)
	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, repos.NewMatches(a.db))
	return later
}

// searchedNow says every stored search was made now: the passes of the
// tests run on a clock two minutes ahead, which would make every preview
// older than its search.
func searchedNow(t *testing.T, matches *repos.Matches) {
	t.Helper()
	for _, f := range stored(t, matches) {
		f.Searched = time.Now()
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
}

// makeSure gives each folder's stored search the test release with this
// match, keeping what the search saw of the folder.
func makeSure(t *testing.T, matches *repos.Matches, want map[string]float64) {
	t.Helper()
	found := stored(t, matches)
	for folder, match := range want {
		f := found[folder]
		f.Candidates = []model.Candidate{{ReleaseID: "11111111-2222-3333-4444-555555555555", Match: match}}
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
}

// carried counts the imports that were carried out or began to be.
func carried(t *testing.T, a *app) (n int) {
	t.Helper()
	list, err := a.changes.List(100)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Kind == model.ChangeImport && c.State != model.StatePlanned {
			n++
		}
	}
	return n
}

// importsShown checks the import state the inbox page shows per folder.
func importsShown(t *testing.T, a *app, want map[string]model.ChangeState) {
	t.Helper()
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Import != want[r.Folder] {
			t.Errorf("%s: import %q, want %q", r.Folder, r.Import, want[r.Folder])
		}
	}
}

// A folder imported before needs no lock: a scan holding it must not keep
// the next pass waiting.
func TestImportSureNoWait(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}

	err := a.changes.Alone(func() error {
		done := make(chan error, 1)
		go func() { done <- a.inbox.Pass(ctx, later, inbox.AlsoImport) }()
		select {
		case err := <-done:
			return err
		case <-time.After(waitLimit):
			t.Error("the pass waits for the lock with nothing to import")
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fading is a writer whose library goes away from the n-th lock on.
type fading struct {
	*apply.Writer
	locks, from int
}

func (f *fading) Lock() (func(), error) {
	f.locks++
	if f.locks >= f.from {
		return nil, fmt.Errorf("%w: gone", apply.ErrFolder)
	}
	return f.Writer.Lock()
}

// withFading rewires the app's changes and inbox to a writer whose
// library goes away from the n-th lock on.
func withFading(t *testing.T, a *app, folders files.Folders, srv *httptest.Server, from int) {
	t.Helper()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	w := &fading{Writer: apply.New(folders, apply.Writable), from: from}
	a.changes = change.New(repos.NewChanges(a.db), repos.NewMark(a.db), w, folders)
	a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)
}

// The library going away during a pass is no album's fault: the pass
// stops and no album is blamed. Only the album whose apply failed leaves
// its preview; none is made for the next.
func TestImportSureLibraryGone(t *testing.T) {
	for _, c := range []struct {
		name    string
		from    int // the first lock that fails
		changes int // stored changes after the pass
	}{
		{"between check and apply", 2, 1},
		{"after the first album", 3, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, folders, matches := autoApp(t, "auto/a", "auto/b")
			later := searchAll(t, a)
			makeSure(t, matches, map[string]float64{"auto/a": 100})
			makeSureAs(t, matches, "auto/b", otherRelease)
			withFading(t, a, folders, twoReleases(t), c.from)

			if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); !errors.Is(err, apply.ErrFolder) {
				t.Errorf("pass: %v, want the library gone", err)
			}
			for folder, f := range stored(t, matches) {
				if f.Problem != "" {
					t.Errorf("%s blamed: %s", folder, f.Problem)
				}
			}
			if list, err := a.changes.List(100); err != nil || len(list) != c.changes {
				t.Errorf("%d changes stored, want %d (%v)", len(list), c.changes, err)
			}
		})
	}
}

// What a failed automatic import leaves planned is no preview of the
// owner's: once the library is back, the next pass plans anew and stores.
func TestImportSureAfterLibraryBack(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/a")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/a": 100})
	srv := counting(t, new(int))
	withFading(t, a, folders, srv, 2)

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); !errors.Is(err, apply.ErrFolder) {
		t.Fatalf("pass: %v, want the library gone", err)
	}
	withFading(t, a, folders, srv, 1000)
	for range 3 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports after the library came back, want 1", n)
	}
}

// otherRelease is a second release of the test data, under another name,
// so its album goes to another folder.
const otherRelease = "99999999-2222-3333-4444-555555555555"

// twoReleases answers with the test release, or under otherRelease with
// the same release named "Day Ferry".
func twoReleases(t *testing.T) *httptest.Server {
	t.Helper()
	release := string(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json"))
	other := strings.Replace(release, `"title": "Night Ferry", "country"`, `"title": "Day Ferry", "country"`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, otherRelease) {
			w.Write([]byte(other))
			return
		}
		w.Write([]byte(release))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// makeSureAs makes a folder's stored search a sure match of a release.
func makeSureAs(t *testing.T, matches *repos.Matches, folder, release string) {
	t.Helper()
	f := stored(t, matches)[folder]
	f.Candidates = []model.Candidate{{ReleaseID: release, Match: 100}}
	if err := matches.Set(f); err != nil {
		t.Fatal(err)
	}
}

// A release MusicBrainz knows without tracks stays so: it is stored as
// the album's problem, not asked for on every pass.
func TestImportSureNoTracks(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	release := strings.Replace(string(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json")), `"media":`, `"media": [], "old-media":`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(release)) }))
	t.Cleanup(srv.Close)
	withFading(t, a, folders, srv, 1000)

	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if stored(t, matches)["auto/new album"].Problem == "" {
		t.Error("no problem stored for a release without tracks")
	}
}

// The setting "sure" decides what imports itself (E-05): 92 % is sure
// from 90 on, not from the default 95.
func TestImportSureSetting(t *testing.T) {
	for _, c := range []struct {
		sure    int
		imports int
	}{{95, 0}, {90, 1}} {
		a, folders, matches := autoApp(t, "auto/new album")
		a.set.Sure = c.sure
		rules, err := readRules(a.set)
		if err != nil {
			t.Fatal(err)
		}
		a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(counting(t, new(int)).URL, "test")), nil, a.changes, matches, repos.NewAlbums(a.db), rules, a.queue)
		later := searchAll(t, a)
		makeSure(t, matches, map[string]float64{"auto/new album": 92})

		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
		if n := carried(t, a); n != c.imports {
			t.Errorf("sure %d: %d imports of 92 %%, want %d", c.sure, n, c.imports)
		}
	}
}

// An album from bootleg keeps its tags and is marked RELEASESTATUS
// bootleg, without asking MusicBrainz (E-03); it is not imported by
// itself.
func TestBootleg(t *testing.T) {
	a, _, matches := autoApp(t, "bootleg/live")
	ctx := context.Background()
	later := searchAll(t, a)
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a bootleg nobody confirmed", n)
	}
	if b, ok := stored(t, matches)["bootleg/live"]; !ok || len(b.Candidates) != 0 {
		t.Errorf("bootleg/live listed %v, searched %+v", ok, b.Candidates)
	}

	p, err := a.inbox.Preview(ctx, "bootleg/live", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(p.Change.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range p.Change.Steps {
		if filepath.Base(step.From.Rel) == "cover.jpg" || plan.Clearing(step) {
			continue // a side file or an original leaving: no tags
		}
		if want := []string{"bootleg"}; !slices.Equal(step.After[model.TagReleaseStatus], want) || len(step.After) != 1 {
			t.Errorf("%s: tags written %v, want only RELEASESTATUS bootleg", step.From.Rel, step.After)
		}
	}
}

// watching runs Watch in mode AlsoImport until the test ends, once it
// takes asks.
func watching(t *testing.T, a *app) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	served := make(chan struct{})
	go func() { a.queue.Serve(ctx); close(served) }()
	go func() { a.inbox.Watch(ctx, inbox.AlsoImport); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped; <-served })
	waitFor(t, "Watch to take asks", a.inbox.Writes)
}

// done counts the imports that finished.
func done(t *testing.T, a *app) (n int) {
	t.Helper()
	list, err := a.changes.List(100)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Kind == model.ChangeImport && c.State == model.StateApplied {
			n++
		}
	}
	return n
}

// waitLimit is how long a test waits for something: long enough for a slow
// machine (the CI's disk takes seconds to save a change, which made 30 s
// fail), short enough to end a hung test. What happens ends the wait at once.
const waitLimit = 2 * time.Minute

// waitFor polls until ok, for at most waitLimit.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A sure album may be in the library already, in a folder nobody may look into: it
// waits until that can be read. The owner is not held up.
func TestImportSureShut(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})
	for _, c := range []struct {
		shut model.Shut
		want int
	}{{model.Shut{"Ann"}, 0}, {nil, 1}} {
		if err := repos.NewAlbums(a.db).SetShut(c.shut); err != nil {
			t.Fatal(err)
		}
		if err := a.inbox.Pass(t.Context(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
		if n := carried(t, a); n != c.want {
			t.Errorf("%q: %d imports, want %d", c.shut, n, c.want)
		}
	}
}

// kontor scan names what it could not read.
func TestScanTellsShut(t *testing.T) {
	var out strings.Builder
	if err := tellShut(&out, func() (model.Shut, error) { return model.Shut{"Ann/Fog"}, nil }); err != nil || !strings.Contains(out.String(), "Ann/Fog") {
		t.Errorf("%q %v", out.String(), err)
	}
}

// A scan that failed says nothing of what an earlier one could not read.
func TestScanFailedShut(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	addBooks(t, folders)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	for _, set := range []func(model.Shut) error{repos.NewAlbums(a.db).SetShut, repos.NewBooks(a.db, booksName).SetShut} {
		if err := set(model.Shut{"Ann/Old"}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out strings.Builder
	if err := a.scanAll(ctx, &out); err == nil || strings.Contains(out.String(), "Ann/Old") {
		t.Errorf("%v\n%s", err, out.String())
	}
}
