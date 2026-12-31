package inbox

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/prepare"
)

// parkWorld is fogWorld with a queue that runs and a journal.
func parkWorld(t *testing.T) *waitWorld {
	t.Helper()
	w := fogSearched(t, "preview/Fog", true)
	must(t, w.KeepRetries(repos.NewJobs(w.db)))
	serve(t, w)
	return w
}

// settled waits until the queue is empty. idle does not do here: the albums of
// an order count as done before the order is kept for the inbox.
func (w *waitWorld) settled(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if len(w.queue.List()) == 0 {
			return
		}
	}
	t.Fatal("still at work")
}

// turnAway runs ask, which the queue reaches while the inbox is away, then
// brings the inbox back and passes over it.
func (w *waitWorld) turnAway(t *testing.T, folder string, ask func() error) {
	t.Helper()
	back := w.loseMark(t)
	must(t, ask())
	w.settled(t)
	back()
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	w.settled(t)
}

// An ask whose turn comes while the inbox is away is done once it is back (#422).
func TestAskWaitsForInbox(t *testing.T) {
	for name, c := range map[string]struct {
		ask  func(w *waitWorld) error
		done func(w *waitWorld) bool
	}{
		"move": {
			func(w *waitWorld) error { _, _, err := w.AskMoves([]string{"preview/Fog"}, "bootleg"); return err },
			func(w *waitWorld) bool {
				moved, err := filepath.Glob(filepath.Join(w.folders[model.RootInbox], "bootleg/Fog/*.flac"))
				return err == nil && len(moved) == 1
			},
		},
		"preview": {
			func(w *waitWorld) error { return w.AskPreview("preview/Fog", foggy, prepare.PreviewAdd, "") },
			func(w *waitWorld) bool {
				planned, err := w.changes.Planned("preview/Fog")
				return err == nil && planned.ID != 0
			},
		},
	} {
		w := parkWorld(t)
		w.turnAway(t, "preview/Fog", func() error { return c.ask(w) })
		if !c.done(w) {
			t.Errorf("%s: not done", name)
		}
	}
}

// So is an order for all clean ones.
func TestOrderWaitsForInbox(t *testing.T) {
	w := parkWorld(t)
	must(t, w.AskPreview("preview/Fog", foggy, prepare.PreviewAdd, ""))
	w.settled(t)
	planned, err := w.changes.Planned("preview/Fog")
	must(t, err)

	w.turnAway(t, "preview/Fog", func() error {
		_, _, err := w.AskCleanStores([]Plan{{Folder: "preview/Fog", ID: planned.ID}})
		return err
	})
	if w.audioIn(t) != 1 {
		t.Error("not stored")
	}
}

// The newest ask for a folder is the one that waits.
func TestNewestAskWaits(t *testing.T) {
	w := parkWorld(t)
	back := w.loseMark(t)
	for _, lane := range []string{"bootleg", "prepare"} {
		_, _, err := w.AskMoves([]string{"preview/Fog"}, lane)
		must(t, err)
		w.settled(t)
	}
	rows, err := repos.NewJobs(w.db).List(awayQueue)
	must(t, err)
	if len(rows) != 1 {
		t.Fatalf("%d wait", len(rows))
	}

	back()
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	w.settled(t)
	moved, err := filepath.Glob(filepath.Join(w.folders[model.RootInbox], "prepare/Fog/*.flac"))
	if err != nil || len(moved) != 1 {
		t.Errorf("not in prepare: %v %v", moved, err)
	}
}
