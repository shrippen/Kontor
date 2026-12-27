package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// A second copy whose disk hangs holds up the first only once, and is not
// begun again until it ended.
func TestMirrorHangs(t *testing.T) {
	stuck := make(chan struct{})
	begun := make(chan struct{}, 9)
	late := make(chan struct{}, 9)
	m := mirror{wait: time.Millisecond, late: func() { late <- struct{}{} }, copy: func() { begun <- struct{}{}; <-stuck }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3 {
			m.run()
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the backup hangs")
	}
	if <-begun; len(begun) != 0 {
		t.Errorf("begun %d times more", len(begun))
	}

	close(stuck)
	select {
	case <-late:
	case <-time.After(5 * time.Second):
		t.Fatal("its end is not told")
	}
	for deadline := time.Now().Add(5 * time.Second); len(begun) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never begun again")
		}
		m.run()
	}
}

// Where the second copy lies is checked until it was found right once: the
// check asks every folder of music and books, and one that hangs would hold the
// copy back for ever.
func TestMirrorChecksOnce(t *testing.T) {
	root := t.TempDir()
	library, copies, config := filepath.Join(root, "music"), filepath.Join(root, "copies"), filepath.Join(root, "config")
	backups := filepath.Join(config, "backups")
	for _, dir := range []string{library, copies, backups} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{set: settings.Settings{Library: library, DatabaseCopy: copies}, backups: backups, backedUp: make(chan struct{}, 1)}
	if err := db.Backup(testkit.Database(t), backups, time.Now()); err != nil {
		t.Fatal(err)
	}
	m := a.newMirror()
	m.run()

	// A library that the check would now refuse shows whether it is asked again.
	if err := errors.Join(os.RemoveAll(copies), os.Remove(library), os.Mkdir(copies, 0o755), os.Symlink(copies, library)); err != nil {
		t.Fatal(err)
	}
	m.run()
	if got, err := os.ReadDir(copies); err != nil || len(got) == 0 {
		t.Errorf("no second copy: %v %v", got, err)
	}
}
