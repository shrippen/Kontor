package main

import (
	"context"
	"testing"
	"time"

	"kontor/internal/services/jobs"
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
	a := &app{queue: jobs.New(), runs: jobs.New(), measures: jobs.New(), examples: jobs.New()}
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

	go a.work(ctx)
	waitFor(t, "the queue that changes nothing", a.examples.Serving)
	if a.queue.Serving() || a.runs.Serving() || a.measures.Serving() {
		t.Error("work began before the repair was over")
	}
	close(stuck)
	waitFor(t, "the queues", func() bool { return a.queue.Serving() && a.runs.Serving() && a.measures.Serving() })
}
