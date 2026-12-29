package change_test

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

func (w world) inboxMark() string {
	return filepath.Join(w.folders[model.RootInbox], scan.InboxMarkName)
}

// adoptLibraryOnly adopts the library and leaves no mark in the inbox.
func (w world) adoptLibraryOnly() error {
	if err := w.adopt(); err != nil {
		return err
	}
	_, err := w.db.Exec("DELETE FROM meta WHERE name = 'inbox'")
	return errors.Join(err, os.RemoveAll(w.inboxMark()))
}

// upload puts a folder of one file into the inbox.
func upload(s *change.Service, folder string) error {
	return s.Receive(model.Place{Root: model.RootInbox, Rel: "auto/" + folder}, func(put change.Put) error {
		return put("1.mp3", strings.NewReader("one"))
	})
}

// unmount leaves the empty mount point of the inbox.
func (w world) unmount(t *testing.T) {
	t.Helper()
	inbox := w.folders[model.RootInbox]
	if err := errors.Join(os.RemoveAll(inbox), os.Mkdir(inbox, 0o755)); err != nil {
		t.Fatal(err)
	}
}

// The first upload marks the inbox; an empty mount point then takes nothing,
// and not one file is read (#395).
func TestUploadNeedsTheInbox(t *testing.T) {
	w := newWorld(t)
	if err := os.RemoveAll(w.inboxMark()); err != nil {
		t.Fatal(err)
	}
	w.db = testkit.Database(t)
	if err := w.adoptLibraryOnly(); err != nil {
		t.Fatal(err)
	}
	if err := upload(w.good(), "Fog"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.inboxMark()); err != nil {
		t.Fatalf("no mark: %v", err)
	}

	w.unmount(t)
	read := false
	fill := func(change.Put) error { read = true; return nil }
	to := model.Place{Root: model.RootInbox, Rel: "auto/Rain"}
	packed := func(change.Put, change.Packed) error { read = true; return nil }
	for name, err := range map[string]error{
		"folder": w.good().Receive(to, fill),
		"ZIP":    w.good().ReceivePacked(to, io.LimitReader(nil, 0), packed),
	} {
		if !errors.Is(err, change.ErrInbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left := testkit.Tree(t, w.folders[model.RootInbox]); read || len(left) != 1 {
		t.Errorf("read %v, written %v", read, left)
	}
	if err := w.good().PresentInbox(); !errors.Is(err, change.ErrInbox) {
		t.Errorf("present: %v", err)
	}

	// Another mark is another disk; no folder at all is none either.
	if err := os.WriteFile(w.inboxMark(), []byte("another\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := upload(w.good(), "Rain"); !errors.Is(err, change.ErrInbox) {
		t.Errorf("another mark: %v", err)
	}
	if err := os.RemoveAll(w.folders[model.RootInbox]); err != nil {
		t.Fatal(err)
	}
	if err := upload(w.good(), "Rain"); !errors.Is(err, change.ErrInbox) {
		t.Errorf("no folder: %v", err)
	}
}

// A look marks an inbox that has a file, never an empty one and never while
// read-only; a mark that is there is taken over.
func TestMarkInbox(t *testing.T) {
	w := newWorld(t)
	w.db = testkit.Database(t)
	if err := os.RemoveAll(w.inboxMark()); err != nil {
		t.Fatal(err)
	}
	marked := func() string {
		data, err := os.ReadFile(w.inboxMark())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	stored := func() string {
		mark, err := repos.NewMark(w.db).Inbox().Get()
		if err != nil {
			t.Fatal(err)
		}
		return mark
	}
	readOnly := w.service(apply.New(w.folders, apply.ReadOnly))

	if err := errors.Join(os.Mkdir(filepath.Join(w.folders[model.RootInbox], "auto"), 0o755), w.good().MarkInbox("auto")); err != nil || marked() != "" {
		t.Errorf("empty: %q, %v", marked(), err)
	}
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "auto/Fog/1.mp3"), nil)
	if err := readOnly.MarkInbox("auto"); err != nil || marked() != "" || stored() != "" {
		t.Errorf("read-only: %q, %q, %v", marked(), stored(), err)
	}
	before := testkit.Tree(t, w.folders[model.RootInbox])
	if err := w.good().MarkInbox("auto"); err != nil || marked() == "" || stored() != marked() {
		t.Errorf("first: %q, %q, %v", marked(), stored(), err)
	}
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootInbox])) {
		t.Error("more than the mark came")
	}

	// A new database takes the mark it finds, though the inbox is empty.
	was := marked()
	w.db = testkit.Database(t)
	if err := os.RemoveAll(filepath.Join(w.folders[model.RootInbox], "auto")); err != nil {
		t.Fatal(err)
	}
	if err := upload(w.good(), "Rain"); err != nil || marked() != was || stored() != was {
		t.Errorf("new database: %q, %q, %v, was %q", marked(), stored(), err, was)
	}
}

// adopt gives an inbox without a mark a new one, never the known one, which an
// empty mount point would carry from then on:
//
//	disk away ─► adopt ─► disk back: refused ─► adopt ─► away again: refused
func TestAdoptInbox(t *testing.T) {
	// The disk was away at adopt, or strays in the mount point got the first
	// mark before the disk was mounted.
	for name, first := range map[string]func(w world){
		"adopted while away": func(w world) {
			if err := w.adopt(); err != nil {
				t.Fatal(err)
			}
		},
		"strays got the mark": func(world) {},
	} {
		w := newWorld(t)
		if err := upload(w.good(), "Fog"); err != nil {
			t.Fatal(err)
		}
		back := w.away(t)
		if name == "strays got the mark" { // the mount point carries the known mark
			disk, err := os.ReadFile(filepath.Join(w.folders[model.RootInbox]+".away", scan.InboxMarkName))
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(os.WriteFile(w.inboxMark(), disk, 0o644),
				os.Remove(filepath.Join(w.folders[model.RootInbox]+".away", scan.InboxMarkName))); err != nil {
				t.Fatal(err)
			}
		}
		first(w)
		point := w.folders[model.RootInbox] + ".point"
		if err := os.Rename(w.folders[model.RootInbox], point); err != nil {
			t.Fatal(err)
		}
		back()

		if err := upload(w.good(), "Rain"); !errors.Is(err, change.ErrInbox) {
			t.Errorf("%s: the disk, before adopt: %v", name, err)
		}
		if err := errors.Join(w.adopt(), upload(w.good(), "Rain")); err != nil {
			t.Errorf("%s: the disk: %v", name, err)
		}
		if err := errors.Join(os.RemoveAll(w.folders[model.RootInbox]), os.Rename(point, w.folders[model.RootInbox])); err != nil {
			t.Fatal(err)
		}
		if err := upload(w.good(), "Snow"); !errors.Is(err, change.ErrInbox) {
			t.Errorf("%s: away again: %v", name, err)
		}
	}
}

// Folders beside the lanes are none of the inbox's: a shut one does not keep
// the look from the music, and a file there marks nothing.
func TestMarkInboxLanes(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newWorld(t)
		w.db = testkit.Database(t)
		if err := os.Remove(w.inboxMark()); err != nil {
			t.Fatal(err)
		}
		inbox := w.folders[model.RootInbox]
		w.write(t, "#other/1.mp3", "x")
		if err := errors.Join(w.good().MarkInbox("auto", "preview"), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(w.inboxMark()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("marked for a file beside the lanes: %v", err)
		}

		shut := filepath.Join(inbox, "#recycle")
		if err := os.Mkdir(shut, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
		w.write(t, "preview/Fog/1.mp3", "x")
		if err := w.good().MarkInbox("auto", "preview"); err != nil {
			t.Errorf("look: %v", err)
		}
		if _, err := os.Stat(w.inboxMark()); err != nil {
			t.Errorf("no mark: %v", err)
		}
	})
}

// away takes the disk of the inbox away and leaves its empty mount point; back
// mounts it again.
func (w world) away(t *testing.T) (back func()) {
	t.Helper()
	inbox := w.folders[model.RootInbox]
	if err := errors.Join(os.Rename(inbox, inbox+".away"), os.Mkdir(inbox, 0o755)); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := errors.Join(os.RemoveAll(inbox), os.Rename(inbox+".away", inbox)); err != nil {
			t.Fatal(err)
		}
	}
}

// refused does what a change needs the inbox for while its disk is away: it
// says so, and nothing moves.
func (w world) refused(t *testing.T, what string, do func() error) {
	t.Helper()
	root := filepath.Dir(w.folders[model.RootLibrary])
	back := w.away(t)
	defer back()
	before := testkit.Tree(t, root)
	shelf := w.library(t)

	if err := do(); !errors.Is(err, change.ErrInbox) {
		t.Errorf("%s: %v", what, err)
	}
	if after := testkit.Tree(t, root); !maps.Equal(after, before) || !maps.Equal(shelf, w.library(t)) {
		t.Errorf("%s: something moved", what)
	}
}

// A crash while the originals are cleared away, or while an import is taken
// back: the repair leaves the change as it is until the inbox is back.
func TestRepairNeedsTheInbox(t *testing.T) {
	music := func(t *testing.T) (world, model.Change) {
		w := newWorld(t)
		return w, w.planned(t, ".flac")
	}
	book := func(t *testing.T) (world, model.Change) {
		w := newShelf(t)
		planned, err := w.good().Preview(w.bookOf(t, readyBook), model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		return w, planned
	}
	for name, plan := range map[string]func(*testing.T) (world, model.Change){"album": music, "book": book} {
		for at := range 2 * tracks {
			w, planned := plan(t)
			failing := w.failing(at, testkit.FailCrashBefore, nil)
			crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
			w.refused(t, fmt.Sprintf("%s: crash at %d", name, at), w.good().Repair)
			if state := w.state(t, planned.ID); state != model.StateRunning {
				t.Errorf("%s: crash at %d: state %s", name, at, state)
			}
			if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateApplied {
				t.Errorf("%s: crash at %d, mounted again: %v, %s", name, at, err, w.state(t, planned.ID))
			}
		}

		for at := range 2 * tracks {
			w, planned := plan(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			failing := w.failing(at, testkit.FailCrashBefore, nil)
			crash(t, func() { _, _ = w.service(failing).Undo(planned.ID) })
			w.refused(t, fmt.Sprintf("%s: undo, crash at %d", name, at), w.good().Repair)
			if state := w.state(t, planned.ID); state != model.StateApplied {
				t.Errorf("%s: undo, crash at %d: state %s", name, at, state)
			}
			if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateUndone {
				t.Errorf("%s: undo, crash at %d, mounted again: %v, %s", name, at, err, w.state(t, planned.ID))
			}
		}
	}
}

// A stuck change is not retried into the empty mount point.
func TestRetryNeedsTheInbox(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	at := tracks + 1 // one original is in the trash
	crash(t, func() { _ = w.service(w.failing(at, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	// Someone else's file takes its place, and the next original changed: the
	// repair turns around and cannot put the first one back.
	odd := w.path(planned.Steps[tracks].From)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})
	testkit.Audio(t, w.path(planned.Steps[at].From), model.Tags{"TITLE": {"edited"}})
	if err := w.good().Repair(); !errors.Is(err, change.ErrChanged) || w.state(t, planned.ID) != model.StateStuck {
		t.Fatalf("repair: %v, %s", err, w.state(t, planned.ID))
	}
	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}

	w.refused(t, "retry", func() error { return w.good().Retry(planned.ID) })
	if state := w.state(t, planned.ID); state != model.StateStuck {
		t.Errorf("state %s", state)
	}
	if err := w.good().Retry(planned.ID); err != nil || w.state(t, planned.ID) != model.StateFailed {
		t.Errorf("mounted again: %v, %s", err, w.state(t, planned.ID))
	}
}

// A preview is not begun, and a change a restored copy knows only the begin of
// is not judged by an empty mount point.
func TestApplyNeedsTheInbox(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	w.refused(t, "apply", func() error { return w.good().Apply(planned.ID) })
	if state := w.state(t, planned.ID); state != model.StatePlanned {
		t.Errorf("state %s", state)
	}

	w.apply(t, planned.ID)
	w.forget(t, planned.ID)
	w.refused(t, "restored", w.good().Repair)
	if state := w.state(t, planned.ID); state != model.StateStuck {
		t.Errorf("state %s", state)
	}
	if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateApplied {
		t.Errorf("mounted again: %v, %s", err, w.state(t, planned.ID))
	}
}

// Taking an import back brings its folder into the inbox: not onto the disk
// below the empty mount point. With the inbox there, it goes.
func TestUndoNeedsTheInbox(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := errors.Join(w.good().MarkInbox(), w.good().Apply(planned.ID)); err != nil {
		t.Fatal(err)
	}
	mark, err := os.ReadFile(w.inboxMark())
	if err != nil {
		t.Fatal(err)
	}
	w.unmount(t)
	library := w.library(t)

	if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrInbox) {
		t.Errorf("undo: %v", err)
	}
	if left := testkit.Tree(t, w.folders[model.RootInbox]); len(left) != 1 || !maps.Equal(library, w.library(t)) {
		t.Errorf("something moved: %v", left)
	}
	if state := w.state(t, planned.ID); state != model.StateApplied {
		t.Errorf("state %s", state)
	}

	if err := os.WriteFile(w.inboxMark(), mark, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Errorf("mounted again: %v", err)
	}
}

// The inbox away is nothing about one album: work that takes from it asks first
// and waits, what only concerns the library goes on.
func TestInboxWritable(t *testing.T) {
	w := newWorld(t)
	if err := w.good().InboxWritable(); err != nil {
		t.Fatal(err)
	}
	back := w.away(t)
	s := w.good()
	if err := s.InboxWritable(); !errors.Is(err, change.ErrInbox) || !change.Unwritable(err) {
		t.Errorf("asked: %v, unwritable %v", err, change.Unwritable(err))
	}
	if err := s.TryWritable(); !errors.Is(err, change.ErrInbox) || !errors.Is(s.Known().Err, change.ErrInbox) {
		t.Errorf("for a page: %v, %v", err, s.Known().Err)
	}
	if err := s.Writable(); err != nil {
		t.Errorf("the library: %v", err)
	}
	if !errors.Is(s.Known().Err, change.ErrInbox) {
		t.Errorf("forgotten after the library answered: %v", s.Known().Err)
	}
	back()
	if err := s.InboxWritable(); err != nil || s.Known().Err != nil {
		t.Errorf("back: %v, %v", err, s.Known().Err)
	}
}

// The same for a mark that cannot be read, not only for one that is missing.
func TestInboxUnreadKept(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newWorld(t)
		s := w.good()
		if err := s.InboxWritable(); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, w.inboxMark())
		for name, ask := range map[string]func() error{"work": s.InboxWritable, "page": s.TryWritable} {
			if err := ask(); err == nil {
				t.Fatalf("%s: no error", name)
			}
			if err := s.Writable(); err != nil || s.Known().Err == nil {
				t.Errorf("%s: %v, kept %v", name, err, s.Known().Err)
			}
		}
	})
}
