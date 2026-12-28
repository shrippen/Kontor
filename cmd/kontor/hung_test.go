package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// A repair that hangs with its disk holds up no start, but the end waits for it.
func TestRepairFirst(t *testing.T) {
	a, stuck, done := &app{}, make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		a.repairFirst(context.Background(), time.Millisecond, func() error { <-stuck; return nil })
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the start hangs")
	}
	close(stuck)
	a.running.Wait()

	repaired := false
	a.repairFirst(context.Background(), time.Minute, func() error { repaired = true; return nil })
	if !repaired {
		t.Error("the pages came before the repair")
	}
}

// Told to stop, the start waits no longer for the repair; what changes music
// waits until it is over.
func TestRepairEnded(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a := opened(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped, stop := context.WithCancel(ctx)
	stop()
	stuck, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		a.repairFirst(stopped, time.Hour, func() error { <-stuck; return nil })
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end waits for the repair")
	}

	a.serveQueues(ctx)
	waitFor(t, "the queue that changes nothing", a.examples.Serving)
	// Asked for meanwhile, it waits; the pages do not say "read-only".
	queues := []*jobs.Queue{a.queue, a.runs, a.measures}
	var ran atomic.Int32
	for _, queue := range queues {
		waitFor(t, "a queue", queue.Serving)
		if err := queue.Add(jobs.Job{Run: func(context.Context) error { ran.Add(1); return nil }}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := ran.Load(); n != 0 {
		t.Errorf("%d jobs began before the repair was over", n)
	}
	close(stuck)
	waitFor(t, "the jobs", func() bool { return ran.Load() == int32(len(queues)) })
	cancel()
	a.running.Wait()
}
