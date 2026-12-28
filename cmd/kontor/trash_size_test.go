package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/history"
	"kontor/internal/testkit"
)

// trashed is the program with these files in the trash of the music.
func trashed(t *testing.T, names ...string) (*app, string) {
	t.Helper()
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/x/1.flac"), nil) // the music is there
	config(t, folders, true)
	a := opened(t)

	trash := folders[model.RootTrash]
	for _, name := range names {
		at := filepath.Join(trash, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte("abc"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return a, trash
}

// lock takes the right to read a folder away.
func lock(t *testing.T, folder string) {
	t.Helper()
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
}

// healthSize measures and returns the size the page on health shows.
func healthSize(t *testing.T, a *app) int64 {
	t.Helper()
	if err := a.health.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		report, err := a.health.Report()
		if err != nil {
			t.Fatal(err)
		}
		if size, counted := report.Trashes[0].Size(); counted {
			return size
		}
	}
	t.Fatal("health has no size of the trash")
	return 0
}

// pageSize counts as the page of the trash does and adds up what it shows.
func pageSize(t *testing.T, a *app) (size int64) {
	t.Helper()
	filter := history.TrashFilter{}
	if _, err := a.history.Trash(filter, 1); err != nil { // asks for the count
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { a.trashLooks.Serve(ctx); close(done) }()
	until(t, func() bool { return len(a.trashLooks.List()) == 0 })
	cancel()
	<-done

	list, err := a.history.Trash(filter, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, bin := range list.Bins {
		if bin.Library == model.MusicLibrary {
			size += bin.Loose.Bytes
		}
	}
	return size
}

// A folder of the trash that may not be read does not cost health its number.
func TestTrashSizeShut(t *testing.T) {
	a, trash := trashed(t, "fog/1.flac", "rain/1.flac")
	lock(t, filepath.Join(trash, "fog"))
	if size := healthSize(t, a); size != 3 {
		t.Errorf("size %d", size)
	}
	if report, err := a.health.Report(); err != nil || report.Trashes[0].Shut != 1 {
		t.Errorf("folders not read: %d, %v", report.Trashes[0].Shut, err)
	}
}

// Before the first music there is no trash either: it holds nothing.
func TestTrashSizeNew(t *testing.T) {
	folders := testkit.Folders(t)
	if err := os.RemoveAll(folders[model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	config(t, folders, true)
	if size := healthSize(t, opened(t)); size != 0 {
		t.Errorf("size %d", size)
	}
}

// Both pages show one size: neither counts Kontor's own files.
func TestTrashSizeAlike(t *testing.T) {
	a, _ := trashed(t, "fog/1.flac", model.OwnPrefix+"mark", ".lock")
	health, page := healthSize(t, a), pageSize(t, a)
	if health != page || page != 3 {
		t.Errorf("health %d, page of the trash %d", health, page)
	}
}

// until waits for what another goroutine does.
func until(t *testing.T, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it did not happen")
		}
	}
}
