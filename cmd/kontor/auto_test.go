package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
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
