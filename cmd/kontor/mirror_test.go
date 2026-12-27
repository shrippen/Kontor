package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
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

// secondCopy is an app with a second folder for copies, beside folders of
// music that hold something.
type secondCopy struct {
	app             *app
	library, copies string
}

func newSecondCopy(t *testing.T) secondCopy {
	t.Helper()
	root := t.TempDir()
	out := secondCopy{library: filepath.Join(root, "music"), copies: filepath.Join(root, "copies")}
	backups := filepath.Join(root, "config", "backups")
	for _, dir := range []string{filepath.Join(out.library, "Ann"), out.copies, backups} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out.app = &app{set: settings.Settings{Library: out.library, DatabaseCopy: out.copies}, backups: backups, backedUp: make(chan struct{}, 1)}
	if err := db.Backup(testkit.Database(t), backups, time.Now()); err != nil {
		t.Fatal(err)
	}
	return out
}

// refused runs the mirror and fails if a copy lands in the folder.
func refused(t *testing.T, m *mirror, dir string) {
	t.Helper()
	m.run()
	if got, err := filepath.Glob(filepath.Join(dir, "kontor-*.db")); err != nil || len(got) != 0 {
		t.Errorf("a copy in the music: %q %v", got, err)
	}
}

// Where the second copy lies is checked until it was found right once: the
// check asks every folder of music and books, and one that hangs would hold the
// copy back for ever.
func TestMirrorChecksOnce(t *testing.T) {
	c := newSecondCopy(t)
	m := c.app.newMirror()
	m.run()

	// A library that the check would now refuse shows whether it is asked again.
	err := errors.Join(os.RemoveAll(c.copies), os.RemoveAll(c.library), os.Mkdir(c.copies, 0o755), os.Symlink(c.copies, c.library),
		os.WriteFile(filepath.Join(c.copies, ".kontor-copies"), nil, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	m.run()
	if got, err := filepath.Glob(filepath.Join(c.copies, "kontor-*.db")); err != nil || len(got) == 0 {
		t.Errorf("no second copy: %v %v", got, err)
	}
}

// A check made while the second folder leads nowhere yet does not count.
func TestMirrorLateTarget(t *testing.T) {
	c := newSecondCopy(t)
	music := c.library + ".away"
	if err := errors.Join(os.Rename(c.library, music), os.Remove(c.copies), os.Symlink(filepath.Join(c.library, "db"), c.copies)); err != nil {
		t.Fatal(err)
	}
	m := c.app.newMirror()
	m.run()

	if err := errors.Join(os.Rename(music, c.library), os.Mkdir(filepath.Join(c.library, "db"), 0o755)); err != nil {
		t.Fatal(err)
	}
	refused(t, m, filepath.Join(c.library, "db"))
}

// Nor one made while the music is not there, though the copy went well.
func TestMirrorLateMusic(t *testing.T) {
	c := newSecondCopy(t)
	music := c.library + ".away"
	if err := errors.Join(os.Rename(c.library, music), os.Mkdir(c.library, 0o755)); err != nil {
		t.Fatal(err)
	}
	m := c.app.newMirror()
	m.run()

	// The music arrives, and it is what the second folder lies in.
	if err := errors.Join(os.Remove(c.library), os.Symlink(c.copies, c.library), os.Remove(filepath.Join(c.copies, "kontor-"+time.Now().Format("2006-01-02")+".db"))); err != nil {
		t.Fatal(err)
	}
	refused(t, m, c.copies)
}

// The page on health tells a second folder without its mark as missing.
func TestMirrorUnmarkedPlace(t *testing.T) {
	c := newSecondCopy(t)
	config := filepath.Dir(c.app.backups)
	c.app.newMirror().run()

	away := func() bool {
		for _, place := range placesOf(config, c.app.set, change.Libraries{}) {
			if place.Kind == health.KindCopy {
				return place.Away != nil && place.Away()
			}
		}
		return false
	}
	if away() {
		t.Error("told as missing with its mark")
	}
	if err := os.Remove(filepath.Join(c.copies, ".kontor-copies")); err != nil {
		t.Fatal(err)
	}
	if !away() {
		t.Error("not told as missing without its mark")
	}
}

// An inbox that arrives later, and is what the second folder lies in, is found:
// a check without it does not count.
func TestMirrorLateInbox(t *testing.T) {
	c := newSecondCopy(t)
	c.app.set.Inbox = filepath.Join(filepath.Dir(c.library), "inbox")
	m := c.app.newMirror()
	m.run()
	if err := errors.Join(os.Symlink(c.copies, c.app.set.Inbox), os.Remove(filepath.Join(c.copies, "kontor-"+time.Now().Format("2006-01-02")+".db"))); err != nil {
		t.Fatal(err)
	}
	refused(t, m, c.copies)
}
