package history_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// wait is how long a test waits for the worker.
const wait = 30 * time.Second

type world struct {
	folders files.Folders
	db      *sql.DB
	log     *repos.Changes
	changes *change.Service
	queue   *jobs.Queue
	history *history.Service
}

// newWorld has a library and a queue nobody serves yet.
func newWorld(t *testing.T) world {
	t.Helper()
	d := testkit.Database(t)

	w := world{folders: testkit.Folders(t), db: d, log: repos.NewChanges(d), queue: jobs.New()}
	w.changes = w.service(apply.New(w.folders, apply.Writable))
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.history = history.New(change.Libraries{model.MusicLibrary: w.changes}, w.log, w.queue)
	return w
}

func (w world) service(writer change.Writer) *change.Service {
	return change.New(w.log, repos.NewMark(w.db), writer, w.folders)
}

func (w world) serving(t *testing.T) world {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	w.until(t, w.queue.Serving)
	return w
}

func (w world) until(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(wait); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

// planned stores an import of two tracks, all the folder holds: a book leaves
// nothing behind.
func (w world) planned(t *testing.T) model.Change {
	t.Helper()
	testkit.Album(t, w.folders, "new", ".flac", 2)
	if err := os.Remove(filepath.Join(w.folders[model.RootInbox], "new", "cover.jpg")); err != nil {
		t.Fatal(err)
	}
	found, err := scan.Folder(w.folders, model.Place{Root: model.RootInbox, Rel: "new"})
	if err != nil {
		t.Fatal(err)
	}

	var wishes []plan.Wish
	for i, track := range found.Tracks {
		sum, err := scan.SumAt(w.folders, track.Place)
		if err != nil {
			t.Fatal(err)
		}
		wishes = append(wishes, plan.Wish{Track: track, Sum: sum, Path: fmt.Sprintf("Artist/Album/%02d.flac", i+1),
			Tags: model.Tags{"ALBUM": {"Album"}, "ALBUMARTIST": {"Artist"}}})
	}
	out, err := plan.Import("new", wishes, nil, nil, model.ImagesKeep)
	if err != nil {
		t.Fatal(err)
	}
	out = plan.Clear(out, "new", time.Now())
	if out, err = w.changes.Preview(out, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return out
}

// imported is planned and carried out.
func (w world) imported(t *testing.T) model.Change {
	t.Helper()
	out := w.planned(t)
	if err := w.changes.Apply(out.ID); err != nil {
		t.Fatal(err)
	}
	return out
}

func (w world) entry(t *testing.T, id int64) history.Entry {
	t.Helper()
	e, err := w.history.Entry(id)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// done waits until what was asked of the change is over.
func (w world) done(t *testing.T, id int64) history.Entry {
	t.Helper()
	w.until(t, func() bool { return !w.entry(t, id).Waiting })
	return w.entry(t, id)
}

func (w world) library(t *testing.T) map[string]string {
	return testkit.Tree(t, w.folders[model.RootLibrary])
}

// An undo asked for is carried out by the queue.
func TestUndo(t *testing.T) {
	w := newWorld(t)
	before := w.library(t)
	c := w.imported(t)
	w = w.serving(t)

	if got := w.entry(t, c.ID); got.Action != history.ActionUndo || got.Why != "" || got.Name != "Album" || got.By != "Artist" {
		t.Errorf("entry %+v", got)
	}
	if err := w.history.AskUndo(c.ID); err != nil {
		t.Fatal(err)
	}

	got := w.done(t, c.ID)
	if got.State != model.StateUndone || got.Action != history.ActionNone || got.Why != "undone" || got.Failed != "" {
		t.Errorf("after the undo: %+v", got)
	}
	if now := w.library(t); !maps.Equal(now, before) {
		t.Errorf("library differs: %v", now)
	}
}

// The list is newest first; an undo is in it and in its album's.
func TestList(t *testing.T) {
	w := newWorld(t)
	c := w.imported(t)
	if _, err := w.changes.Undo(c.ID); err != nil {
		t.Fatal(err)
	}

	entries, more, err := w.history.Page(model.ChangeFilter{}, 1)
	if err != nil || more || len(entries) != 2 || entries[0].Kind != model.ChangeUndo || entries[0].Why != "undo" {
		t.Errorf("page: %v %v %+v", err, more, entries)
	}
	if of, err := w.history.Of("Artist/Album"); err != nil || len(of) != 2 {
		t.Errorf("of the folder: %v %d", err, len(of))
	}
}

// A file changed since: the undo is refused, the reason shows, nothing
// changes.
func TestUndoRefused(t *testing.T) {
	w := newWorld(t)
	c := w.imported(t)
	w = w.serving(t)
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], "Artist/Album/01.flac"), model.Tags{"TITLE": {"edited"}})
	before := w.library(t)

	if err := w.history.AskUndo(c.ID); err != nil {
		t.Fatal(err)
	}
	got := w.done(t, c.ID)
	if got.State != model.StateApplied || got.Failed == "" || got.Action != history.ActionUndo {
		t.Errorf("entry %+v", got)
	}
	if now := w.library(t); !maps.Equal(now, before) {
		t.Errorf("library differs: %v", now)
	}
	if entries, _, err := w.history.Page(model.ChangeFilter{}, 1); err != nil || len(entries) != 1 {
		t.Errorf("a refused undo left an entry: %v %d", err, len(entries))
	}

	// Taken back past the queue, as "kontor undo" does: the reason is old.
	if err := w.log.SetState(c.ID, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	if got := w.entry(t, c.ID); got.Failed != "" {
		t.Errorf("undone, but still says %q", got.Failed)
	}
}

// refused checks that the change has no undo, for this reason.
func (w world) refused(t *testing.T, id int64, why history.Why, other int64) {
	t.Helper()
	if got := w.entry(t, id); got.Action != history.ActionNone || got.Why != why || got.Other != other {
		t.Errorf("change %d: action %q, why %q, other %d; want none, %q, %d", id, got.Action, got.Why, got.Other, why, other)
	}
	if err := w.history.AskUndo(id); !errors.Is(err, history.ErrNotNow) {
		t.Errorf("undo of change %d: %v, want ErrNotNow", id, err)
	}
	if err := w.history.AskRetry(id); !errors.Is(err, history.ErrNotNow) {
		t.Errorf("retry of change %d: %v, want ErrNotNow", id, err)
	}
}

// A preview changed nothing: it is not in the history, but its page is there.
func TestNoPreviews(t *testing.T) {
	w := newWorld(t).serving(t)
	c := w.planned(t)
	page, more, err := w.history.Page(model.ChangeFilter{}, 1)
	if err != nil || more || len(page) != 0 {
		t.Errorf("page %v, more %v, %v, want none", page, more, err)
	}
	of, err := w.history.Of(c.Folder)
	if err != nil || len(of) != 0 {
		t.Errorf("album %v, %v, want none", of, err)
	}
	w.entry(t, c.ID)
}

// No undo of a planned change, one taken back, or one the album was written
// after; no retry of any that is not stuck.
func TestNotPossible(t *testing.T) {
	w := newWorld(t).serving(t)
	planned := w.planned(t)
	w.refused(t, planned.ID, "planned", 0)

	if err := w.changes.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	later, err := w.log.Add(model.Change{Kind: model.ChangeImport, State: model.StateApplied, Folder: planned.Folder, Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	w.refused(t, planned.ID, "later", later)

	if err := w.log.SetState(later, model.StateUndone, ""); err != nil {
		t.Fatal(err)
	}
	w.refused(t, later, "undone", 0)
}

// An old preview may be carried out after a newer change of the album: then it is
// the later one, and the newer one waits for it (#363).
func TestLaterByTurn(t *testing.T) {
	w := newWorld(t).serving(t)
	add := func() int64 {
		t.Helper()
		id, err := w.log.Add(model.Change{Kind: model.ChangeEdit, State: model.StatePlanned, Folder: "Ann/Fog", Created: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	old, newer := add(), add()
	for _, id := range []int64{newer, old} {
		if err := w.log.SetState(id, model.StateApplied, ""); err != nil {
			t.Fatal(err)
		}
	}

	w.refused(t, newer, "later", old)
	if got := w.entry(t, old); got.Action != history.ActionUndo {
		t.Errorf("the later one: %+v", got)
	}
	lines, _, err := w.history.Page(model.ChangeFilter{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		if held := line.ID == newer; held != (line.Cause != nil && line.Cause.ID == old) {
			t.Errorf("line %+v", line)
		}
	}
}

func TestReadOnly(t *testing.T) {
	w := newWorld(t) // the queue is not served
	c := w.imported(t)
	if got := w.entry(t, c.ID); got.Action != history.ActionNone || got.Why != "" {
		t.Errorf("entry %+v", got)
	}
	if err := w.history.AskUndo(c.ID); !errors.Is(err, history.ErrReadOnly) {
		t.Errorf("got %v, want ErrReadOnly", err)
	}
	if _, err := w.history.Entry(c.ID + 1); !errors.Is(err, history.ErrNoChange) {
		t.Errorf("got %v, want ErrNoChange", err)
	}
}

// A stuck change is offered a retry, which ends it once the way is free.
func TestRetry(t *testing.T) {
	w := newWorld(t)
	c := w.planned(t)
	failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: 1, How: testkit.FailCrashBefore}
	func() {
		defer func() { _ = recover() }()
		_ = w.service(failing).Apply(c.ID)
	}()
	odd := filepath.Join(w.folders[model.RootLibrary], c.Steps[0].To.Rel)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})
	if err := w.changes.Repair(); err == nil {
		t.Fatal("repair worked")
	}

	w = w.serving(t)
	if got := w.entry(t, c.ID); got.State != model.StateStuck || got.Action != history.ActionRetry {
		t.Fatalf("entry %+v", got)
	}
	if err := w.history.AskUndo(c.ID); !errors.Is(err, history.ErrNotNow) {
		t.Errorf("undo of a stuck change: %v", err)
	}
	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	if err := w.history.AskRetry(c.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.done(t, c.ID); got.State != model.StateFailed || got.Failed != "" {
		t.Errorf("after the retry: %+v", got)
	}
}

// A book lies in one that was moved, and a change of it is stuck: change.Undo
// would refuse, so no button is offered.
func TestUndoAroundStuck(t *testing.T) {
	w := newWorld(t).serving(t)
	log := repos.NewChanges(w.db)
	add := func(c model.Change) int64 {
		c.Origin, c.Title = model.OriginOwner, c.Folder
		id, err := log.Add(c)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	move := add(model.Change{Kind: model.ChangeMove, Folder: "Ann/b", Replaces: "Ann/a", State: model.StateApplied})
	if got := w.entry(t, move); got.Action != history.ActionUndo {
		t.Fatalf("%+v", got)
	}
	inner := add(model.Change{Kind: model.ChangeText, Folder: "Ann/b/N", State: model.StateStuck})
	w.refused(t, move, "open", inner)
}
