package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/originals"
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
	if err := a.originals.AskOriginals(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-a.due[booksName]:
	case <-time.After(10 * time.Second):
		t.Errorf("no scan ordered: %+v", a.originals.Checking())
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

	found, err := a.originals.Review()
	if err != nil || found.CanCheck || !found.Reading {
		t.Errorf("%+v, %v", found, err)
	}
}

// withBackup is the program over a library of books and one original.
func withBackup(t *testing.T) (a *app, original string) {
	t.Helper()
	folders := testkit.Folders(t)
	config(t, folders, false)
	addBooks(t, folders)
	backup := t.TempDir()
	settingsText(t, func(old string) string { return old + "\nbackup: " + backup + "\n" })
	original = filepath.Join(backup, "Fog", "1.mp3")
	testkit.Audio(t, original, model.Tags{"ALBUM": {"Fog"}})
	a = opened(t)
	if err := a.libraries.Adopt(booksName); err != nil {
		t.Fatal(err)
	}
	return a, original
}

// The guard of the originals is there as soon as the program is wired: kontor
// apply moves none that is not sure and checked.
func TestApplyAsksTheGuard(t *testing.T) {
	a, original := withBackup(t)
	sum, err := scan.SumAt(files.Folders{model.RootBackup: a.set.Backup}, model.Place{Root: model.RootBackup, Rel: "Fog/1.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	planned, err := plan.Retire("Fog", []plan.Held{{Name: "1.mp3", Sum: sum}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = a.libraries[booksName].Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}

	err = a.onChange(io.Discard, "apply", strconv.FormatInt(planned.ID, 10))
	// ErrNoOriginal is the guard's own: without one it would be ErrNoBackup.
	if !errors.Is(err, originals.ErrNoOriginal) {
		t.Errorf("apply: %v", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Error(err)
	}
}

// A move asked for before a restart comes back, as it was kept.
func TestRetireComesBack(t *testing.T) {
	a, original := withBackup(t)
	journal := repos.NewJobs(a.db)
	kept := `{"book":{"Library":"` + booksName + `","Folder":"Ann/Fog"},"seen":"x"}`
	if _, err := journal.Add(fixesQueue, "originals.retire", "Fog", []byte(kept)); err != nil {
		t.Fatal(err)
	}
	a.restoreJobs()
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { a.fixes.Serve(ctx); close(served) }()
	defer func() { stop(); <-served }()

	deadline := time.Now().Add(20 * time.Second)
	for a.fixes.Busy("originals.retire", "Fog") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Nothing has read the library here, which the job says.
	if err := a.fixes.Err("originals.retire", "Fog"); err == nil || !strings.Contains(err.Error(), "not read") {
		t.Errorf("the job: %v", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Error(err)
	}
}
