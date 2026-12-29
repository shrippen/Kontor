package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
	"kontor/internal/testkit"
)

// unmounted leaves the empty mount point of an inbox.
func unmounted(t *testing.T, inbox string) {
	t.Helper()
	if err := errors.Join(os.RemoveAll(inbox), os.Mkdir(inbox, 0o755)); err != nil {
		t.Fatal(err)
	}
}

// uploaded puts a folder into the inbox, as the browser does.
func uploaded(t *testing.T, folder string) error {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	return a.changes.Receive(model.Place{Root: model.RootInbox, Rel: "auto/" + folder}, func(put change.Put) error {
		return put("1.mp3", strings.NewReader("one"))
	})
}

// The page on health tells an inbox without its mark as not mounted, and a
// database put back from a copy still knows the mark (#395).
func TestInboxAway(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	inbox, dir := folders[model.RootInbox], os.Getenv(configEnv)
	away := func() bool {
		a, err := open()
		if err != nil {
			t.Fatal(err)
		}
		defer a.db.Close()
		for _, place := range placesOf(dir, a.set, a.libraries) {
			if place.Kind == health.KindInbox {
				return place.Away != nil && place.Away()
			}
		}
		return false
	}
	if err := uploaded(t, "Fog"); err != nil || away() {
		t.Fatalf("with its disk: %v, away %v", err, away())
	}
	onDatabase(t, func(d *sql.DB) {
		if err := db.Backup(d, filepath.Join(dir, backupDir), time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	})

	unmounted(t, inbox)
	if !away() {
		t.Error("not told as away")
	}
	kontor(t, "restore", "kontor-2026-12-20.db")
	if err := uploaded(t, "Rain"); !errors.Is(err, change.ErrInbox) {
		t.Errorf("after restore: %v", err)
	}

	// The owner confirms what is there now.
	kontor(t, "adopt")
	if _, err := os.Stat(filepath.Join(inbox, scan.InboxMarkName)); err != nil || away() {
		t.Errorf("after adopt: %v, away %v", err, away())
	}
	if err := uploaded(t, "Rain"); err != nil {
		t.Error(err)
	}
}

// adopt says what it did with the inbox, and where; if it may not write its
// mark, it says that the library is adopted all the same.
func TestAdoptSaysInbox(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		folders := testkit.Folders(t)
		config(t, folders, false)
		inbox := folders[model.RootInbox]
		for _, want := range []string{"the music is adopted", "is as known"} {
			if out := kontor(t, "adopt"); !strings.Contains(out, want) {
				t.Errorf("lacks %q: %q", want, out)
			}
		}
		unmounted(t, inbox)
		if out := kontor(t, "adopt"); !strings.Contains(out, "a new mark") || !strings.Contains(out, inbox) {
			t.Errorf("new: %q", out)
		}

		unmounted(t, inbox)
		if err := os.Chmod(inbox, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(inbox, 0o755) })
		err := run(context.Background(), []string{"adopt"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "the music is adopted; only the mark of the inbox is missing") {
			t.Errorf("shut: %v", err)
		}
	})
}

// adopt that gives the inbox another mark tells of the changes that wait for it.
func TestAdoptTellsWaiting(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	onDatabase(t, func(d *sql.DB) {
		step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "auto/Fog/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "t/1.mp3"}}
		change := model.Change{Kind: model.ChangeImport, Title: "Fog", Folder: "auto/Fog", State: model.StateRunning, Steps: []model.Step{step}}
		if _, err := repos.NewChanges(d).Add(change); err != nil {
			t.Fatal(err)
		}
	})
	const hint = "changes [1] wait for the inbox"
	if out := kontor(t, "adopt"); strings.Contains(out, hint) {
		t.Errorf("nothing new: %q", out)
	}
	unmounted(t, folders[model.RootInbox])
	if out := kontor(t, "adopt"); !strings.Contains(out, hint) {
		t.Errorf("a new mark: %q", out)
	}
}
