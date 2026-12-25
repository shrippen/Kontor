package change_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// heldWriter stands still in its first step, as in a long copy, until free is closed.
type heldWriter struct {
	*apply.Writer
	begun, free chan struct{}
}

func (h *heldWriter) Do(step model.Step) error {
	select {
	case <-h.begun:
	default:
		close(h.begun)
	}
	<-h.free
	return h.Writer.Do(step)
}

func (w world) slow() *heldWriter {
	return &heldWriter{Writer: apply.New(w.folders, apply.Writable), begun: make(chan struct{}), free: make(chan struct{})}
}

// told looks, as another process would, and says whether a change is told as not over.
func (w world) told(t *testing.T, mode apply.Mode) bool {
	t.Helper()
	if err := w.service(apply.New(w.folders, mode)).NoteCut(); err != nil {
		t.Fatal(err)
	}
	found, err := repos.NewChanges(w.db).NotOver()
	if err != nil {
		t.Fatal(err)
	}
	return found.Count > 0
}

// cut leaves an import that a crash interrupted.
func (w world) cut(t *testing.T) model.Change {
	t.Helper()
	planned := w.planned(t, ".flac")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	if state := w.state(t, planned.ID); state != model.StateRunning {
		t.Fatalf("no use: %s", state)
	}
	return planned
}

// A change that runs is never told as interrupted, however long it takes, nor is one that
// was, once the repair is at it.
func TestCutNever(t *testing.T) {
	for name, repairs := range map[string]bool{"runs": false, "is repaired": true} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			held, done := w.slow(), make(chan error, 1)
			if repairs {
				w.cut(t)
				if !w.told(t, apply.Writable) {
					t.Fatal("not told before the repair")
				}
				go func() { done <- w.service(held).Repair() }()
			} else {
				planned := w.planned(t, ".flac")
				go func() { done <- w.service(held).Apply(planned.ID) }()
			}

			<-held.begun
			for _, mode := range []apply.Mode{apply.Writable, apply.ReadOnly} {
				if w.told(t, mode) {
					t.Errorf("told while a writer is at it, mode %v", mode)
				}
			}
			close(held.free)
			if err := <-done; err != nil || w.told(t, apply.Writable) {
				t.Errorf("told once it is over; %v", err)
			}
		})
	}
}

// Looks that come at any moment of many changes find none of them interrupted.
func TestCutAnyMoment(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	done := make(chan error, 1)
	go func() {
		err := w.good().Apply(planned.ID)
		for id := planned.ID; err == nil && id < planned.ID+20; { // back and forth
			var back model.Change
			if back, err = w.good().Undo(id); err == nil {
				id = back.ID
				next := planned
				if next, err = w.good().Preview(planned, model.OriginOwner); err == nil {
					id, err = next.ID, w.good().Apply(next.ID)
				}
			}
		}
		done <- err
	}()
	for looks := 0; ; looks++ {
		select {
		case err := <-done:
			if t.Logf("%d looks", looks); err != nil || looks == 0 {
				t.Errorf("%v", err)
			}
			return
		default:
		}
		if err := w.good().NoteCut(); err != nil {
			t.Fatal(err)
		}
		var cut int
		if err := w.db.QueryRow("SELECT count(*) FROM changes WHERE note = 'interrupted'").Scan(&cut); err != nil || cut > 0 {
			t.Fatalf("%d told, %v", cut, err)
		}
	}
}

// One that was interrupted is told until it is over, also where the disk with the lock is
// away, or its mount point empty. If only the file of the lock is missing nobody can tell.
func TestCutTold(t *testing.T) {
	// swap has the folders of the disk be others, empty ones for a mount point.
	trash := func(w world) string { return w.folders[model.RootTrash] }
	swap := func(w world, from, to string) error {
		return errors.Join(os.Rename(trash(w)+from, trash(w)+to), os.Rename(w.folders[model.RootLibrary]+from, w.folders[model.RootLibrary]+to))
	}
	for name, c := range map[string]struct {
		mode apply.Mode
		away func(w world) error
		want bool
	}{
		"writable":    {apply.Writable, func(world) error { return nil }, true},
		"read-only":   {apply.ReadOnly, func(world) error { return nil }, true},
		"not mounted": {apply.Writable, func(w world) error { return swap(w, "", " away") }, true},
		"empty mount point": {apply.ReadOnly, func(w world) error {
			return errors.Join(swap(w, "", " away"), os.Mkdir(trash(w), 0o755), os.Mkdir(w.folders[model.RootLibrary], 0o755))
		}, true},
		"no lock": {apply.Writable, func(w world) error { return os.Remove(filepath.Join(trash(w), ".lock")) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			planned := w.cut(t)
			if err := c.away(w); err != nil {
				t.Fatal(err)
			}
			if got := w.told(t, c.mode); got != c.want {
				t.Fatalf("told: %v", got)
			}
			found, err := w.good().Get(planned.ID)
			if err != nil || found.Cut != c.want || found.Note != "" {
				t.Errorf("%v, note %q, %v", found.Cut, found.Note, err)
			}
			if _, err := os.Stat(trash(w) + " away"); err == nil {
				_, _ = os.Remove(trash(w)), os.Remove(w.folders[model.RootLibrary]) // the mount points
				if err := swap(w, " away", ""); err != nil {
					t.Fatal(err)
				}
			}

			if err := w.good().Repair(); err != nil || w.told(t, apply.Writable) || w.state(t, planned.ID) != model.StateApplied {
				t.Errorf("told after the repair, or not repaired: %v", err)
			}
		})
	}
}

// Many changes and none that failed or runs cost a page next to nothing.
func TestSpeedNotOver(t *testing.T) {
	w := newWorld(t)
	if _, err := w.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 30000)
		INSERT INTO changes (kind, title, folder, state, created) SELECT 'edit', 'x', 'Ann/' || (i % 3000), iif(i % 10 = 0, 'failed', 'applied'), 0 FROM n`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(`UPDATE changes SET library = 'Novels', kind = 'text' WHERE folder < 'Ann/2';
		INSERT INTO books (library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio, broken, color, chapters_read, again, description)
			SELECT DISTINCT library, folder, '', '', '', '', '', '', '', '', 0, '', 1, 0, '', 0, 0, '' FROM changes WHERE library <> ''`); err != nil {
		t.Fatal(err)
	}
	log := repos.NewChanges(w.db)
	start := time.Now()
	_, err := log.NotOver()
	if found, failed := log.Failed(); err != nil || failed != nil || found["Novels"].Count == 0 {
		t.Fatal(found, err, failed)
	}
	if took := time.Since(start); took > notOverLimit {
		t.Errorf("took %v", took)
	} else {
		t.Log(took)
	}
}
