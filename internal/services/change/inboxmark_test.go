package change_test

import (
	"errors"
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

	if err := errors.Join(os.Mkdir(filepath.Join(w.folders[model.RootInbox], "auto"), 0o755), w.good().MarkInbox()); err != nil || marked() != "" {
		t.Errorf("empty: %q, %v", marked(), err)
	}
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "auto/Fog/1.mp3"), nil)
	if err := readOnly.MarkInbox(); err != nil || marked() != "" || stored() != "" {
		t.Errorf("read-only: %q, %q, %v", marked(), stored(), err)
	}
	before := testkit.Tree(t, w.folders[model.RootInbox])
	if err := w.good().MarkInbox(); err != nil || marked() == "" || stored() != marked() {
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

// adopt confirms the inbox too, also while the library is fine: the mark that
// got lost is laid anew, another one is taken over.
func TestAdoptInbox(t *testing.T) {
	w := newWorld(t)
	if err := upload(w.good(), "Fog"); err != nil {
		t.Fatal(err)
	}
	for name, mark := range map[string]string{"lost": "", "another": "another\n"} {
		w.unmount(t)
		if mark != "" {
			if err := os.WriteFile(w.inboxMark(), []byte(mark), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := upload(w.good(), name); !errors.Is(err, change.ErrInbox) {
			t.Errorf("%s: before adopt: %v", name, err)
		}
		if err := errors.Join(w.adopt(), upload(w.good(), name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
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
