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
	importsShown(t, a, map[string]model.ChangeState{"auto/Ärger": model.StateApplied})

	id, _, err := a.changes.Tried("auto/Ärger")
	if err != nil || id == 0 {
		t.Fatalf("tried %d %v", id, err)
	}
	if _, err := a.changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports after the undo, want 1: the undo stands", n)
	}
}

// A preview the owner made before the album imported itself must not
// import it a second time.
func TestImportSureOnce(t *testing.T) {
	a, _, matches := autoApp(t, "auto/new album")
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})

	own, err := a.inbox.Preview(ctx, "auto/new album", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(own.Change.ID); err == nil {
		t.Error("the owner's old preview imported the album a second time")
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1", n)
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
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, matches, rules)
	a.inbox.SetClock(func() time.Time { return time.Now().Add(2 * time.Minute) })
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
	return later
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
		case <-time.After(2 * time.Second):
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
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, repos.NewMatches(a.db), rules)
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
		a.inbox = inbox.New(folders, musicbrainz.New(counting(t, new(int)).URL, "test"), a.changes, matches, rules)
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

	p, err := a.inbox.Preview(ctx, "bootleg/live", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(p.Change.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range p.Change.Steps {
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
	go func() { a.inbox.Watch(ctx, inbox.AlsoImport); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped })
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

// waitFor polls until ok, for at most five seconds.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The owner stores an album from preview as one of its releases, and one
// from bootleg as it is, marked; nothing else imports (E-02, E-03).
func TestAsk(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	if err := a.inbox.Ask("preview/new album", "11111111-2222-3333-4444-555555555555"); !errors.Is(err, inbox.ErrReadOnly) {
		t.Errorf("ask before Watch writes: %v, want ErrReadOnly", err)
	}
	watching(t, a)

	if err := a.inbox.Ask("preview/new album", "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Ask("bootleg/live", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both imports", func() bool { return done(t, a) == 2 })
	importsShown(t, a, map[string]model.ChangeState{"preview/new album": model.StateApplied, "bootleg/live": model.StateApplied})

	id, _, err := a.changes.Tried("bootleg/live")
	if err != nil || id == 0 {
		t.Fatalf("tried %d %v", id, err)
	}
	change, err := a.changes.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range change.Steps {
		if want := []string{"bootleg"}; !slices.Equal(step.After[model.TagReleaseStatus], want) || len(step.After) != 1 {
			t.Errorf("%s: tags written %v, want only RELEASESTATUS bootleg", step.From.Rel, step.After)
		}
	}
}

// Only what the search found may be stored, and a bootleg only as it is.
func TestAskRefused(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	for _, c := range []struct {
		folder, release string
		want            error
	}{
		{"preview/new album", "99999999-2222-3333-4444-555555555555", inbox.ErrNoRelease},
		{"preview/new album", "", inbox.ErrNoRelease},
		{"bootleg/live", "11111111-2222-3333-4444-555555555555", inbox.ErrNoRelease},
		{"preview/gone", "11111111-2222-3333-4444-555555555555", inbox.ErrNoFolder},
		{"../library/x", "", inbox.ErrNoFolder},
	} {
		if err := a.inbox.Ask(c.folder, c.release); !errors.Is(err, c.want) {
			t.Errorf("ask %q as %q: %v, want %v", c.folder, c.release, err, c.want)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of refused asks", n)
	}
}

// The same album asked twice is imported once; the asks wait in line, so
// the last one, another album, tells that the first two were served.
func TestAskTwice(t *testing.T) {
	a, _, matches := autoApp(t, "preview/new album", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	for _, ask := range [][2]string{{"preview/new album", "11111111-2222-3333-4444-555555555555"}, {"preview/new album", "11111111-2222-3333-4444-555555555555"}, {"bootleg/live", ""}} {
		if err := a.inbox.Ask(ask[0], ask[1]); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "the last ask", func() bool { return done(t, a) >= 2 })
	list, err := a.changes.List(100)
	if err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 2 {
		t.Errorf("%d imports, want 2 (the album once, the bootleg)", n)
	}
	if len(list) != 2 {
		t.Errorf("%d changes stored, want 2: the second ask of an album plans nothing", len(list))
	}
	// A second try, refused by the change service, would leave its reason.
	if p := stored(t, matches)["preview/new album"].Problem; p != "" {
		t.Errorf("the album has the problem %q: the second ask was tried", p)
	}
}

// An ask for a folder written to since its search stores nothing (E-06);
// the ask after it, another album, tells that the first was served.
func TestAskStale(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album", "bootleg/live")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	extra := filepath.Join(folders[model.RootInbox], "preview/new album/booklet.pdf")
	if err := os.WriteFile(extra, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Ask("preview/new album", "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Ask("bootleg/live", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the last ask", func() bool { return done(t, a) >= 1 })

	if id, _, err := a.changes.Tried("preview/new album"); err != nil || id != 0 {
		t.Errorf("folder written to since its search: import %d tried (%v), want none", id, err)
	}
}
