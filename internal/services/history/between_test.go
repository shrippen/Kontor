package history_test

import (
	"context"
	"strconv"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// An undo that ends while its page is read still shows there: the page read
// the change of before its end.
func TestUndoEndsWhileRead(t *testing.T) {
	w := newWorld(t)
	c := w.imported(t)
	w = w.serving(t)

	// The undo waits behind a job held open.
	free := make(chan struct{})
	if err := w.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-free; return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := w.history.AskUndo(c.ID); err != nil {
		t.Fatal(err)
	}

	// It ends right after the page has read the change.
	read := testkit.Between(t, w.db, "FROM changes WHERE id", func() {
		close(free)
		w.until(t, func() bool { return !w.queue.Busy("history.undo", strconv.FormatInt(c.ID, 10)) })
	})
	reader := history.New(change.Libraries{model.MusicLibrary: w.changes}, repos.NewChanges(read), w.queue)

	got, err := reader.Entry(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Waiting && got.State != model.StateUndone {
		t.Errorf("neither waiting nor undone: %s, action %q", got.State, got.Action)
	}
}

// An undo that is read as done waits no more, though its job is not over yet.
func TestUndoneWaitsNoMore(t *testing.T) {
	w := newWorld(t)
	c := w.imported(t)
	w = w.serving(t)
	if err := w.history.AskUndo(c.ID); err != nil {
		t.Fatal(err)
	}
	key := strconv.FormatInt(c.ID, 10)
	w.until(t, func() bool { return !w.queue.Busy("history.undo", key) })

	// As between the end of the change and that of its job.
	free := make(chan struct{})
	defer close(free)
	if err := w.queue.Add(jobs.Job{Kind: "history.undo", Key: key, Run: func(context.Context) error { <-free; return nil }}); err != nil {
		t.Fatal(err)
	}

	got, err := w.history.Entry(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.StateUndone || got.Waiting {
		t.Errorf("state %s, waiting %v", got.State, got.Waiting)
	}
}
