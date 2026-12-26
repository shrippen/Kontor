package main

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The check of the originals orders the scan of a library on the way the
// server reads it, read-only too.
func TestCheckOrdersTheScan(t *testing.T) {
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	folders := testkit.Folders(t)
	config(t, folders, true)
	addBooks(t, folders)
	backup := t.TempDir()
	settingsText(t, func(old string) string { return old + "\nbackup: " + backup + "\n" })
	a := opened(t)

	// A change no scan has seen, and that rang none.
	log := repos.NewChanges(a.db).Of(booksName)
	if _, err := log.Add(model.Change{Kind: model.ChangeShelve, Folder: "Fog", State: model.StateApplied, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { a.checks.Serve(ctx); close(served) }()
	defer func() { stop(); <-served }()
	if err := a.books.AskOriginals(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-a.due[booksName]:
	case <-time.After(10 * time.Second):
		t.Errorf("no scan ordered: %+v", a.books.Checking())
	}
}

// Without ffmpeg backup is still read for the page; only the check is shut.
func TestOriginalsWithoutFfmpeg(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, true)
	addBooks(t, folders)
	backup := t.TempDir()
	settingsText(t, func(old string) string { return old + "\nbackup: " + backup + "\n" })
	t.Setenv("PATH", t.TempDir())
	a := opened(t)

	found, err := a.books.Review()
	if err != nil || found.CanCheck || !found.Reading {
		t.Errorf("%+v, %v", found, err)
	}
}
