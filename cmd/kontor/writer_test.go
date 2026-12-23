package main

import (
	"os"
	"syscall"
	"testing"

	"kontor/internal/drivers/rsync"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The program itself moves files to a trash on another file system; without
// rsync it says so.
func TestWriterCrosses(t *testing.T) {
	if _, err := rsync.New(rsync.Program); err != nil {
		t.Skip(err)
	}
	trash, err := os.MkdirTemp("/dev/shm", "kontor-test-")
	if err != nil {
		t.Skip("no second file system")
	}
	defer os.RemoveAll(trash)
	folders := testkit.Folders(t)
	here, hereErr := os.Stat(folders[model.RootLibrary])
	there, thereErr := os.Stat(trash)
	if hereErr != nil || thereErr != nil {
		t.Fatal(hereErr, thereErr)
	}
	if here.Sys().(*syscall.Stat_t).Dev == there.Sys().(*syscall.Stat_t).Dev {
		t.Skip("no second file system")
	}
	folders[model.RootTrash] = trash

	testkit.Album(t, folders, "a", ".flac", 1)
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "a/track 1.flac"}, To: model.Place{Root: model.RootTrash, Rel: "a/1.flac"}}
	if err := newWriter(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(trash + "/a/1.flac"); err != nil {
		t.Error(err)
	}

	t.Setenv("PATH", "")
	if err := newWriter(folders, apply.Writable).Trashable(model.RootLibrary); err == nil {
		t.Error("no rsync, and no error")
	}
}
