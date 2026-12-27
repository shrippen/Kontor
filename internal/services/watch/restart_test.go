package watch

import (
	"context"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// keeping wires the world to a queue that keeps in its database, as a start of
// the program does.
func (w *world) keeping(t *testing.T) (*jobs.Queue, *repos.Jobs) {
	t.Helper()
	w.open(t)
	d, err := db.Open(w.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	journal, queue := repos.NewJobs(d), jobs.New()
	queue.Keep("follows", journal)
	w.UseJobs(queue)
	return queue, journal
}

// The owner's search and his look for releases are done after a restart.
func TestAsksOutliveRestart(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today())}
	w.keeping(t)
	if err := w.AskSearch(model.WatchLabel, "Fog"); err != nil {
		t.Fatal(err)
	}
	if err := w.AskReleases(ann); err != nil {
		t.Fatal(err)
	}

	queue, journal := w.keeping(t)
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(time.Minute); len(queue.List()) > 0 || !queue.Serving(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}

	if got := w.Searched(model.WatchLabel, "Fog"); !got.Done || len(got.Found) != 1 || got.Failed != nil {
		t.Errorf("search %+v", got)
	}
	if len(w.source.asked) != 1 {
		t.Errorf("asked %v", w.source.asked)
	}
	if left, err := journal.List("follows"); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}
