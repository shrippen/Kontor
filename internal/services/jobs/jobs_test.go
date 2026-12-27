package jobs_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/services/jobs"
)

const (
	kind jobs.Kind = "test"
	// wait is how long a test waits for the worker.
	wait = 30 * time.Second
)

// serving runs the queue until the test ends.
func serving(t *testing.T, q *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { q.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(wait); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func add(t *testing.T, q *jobs.Queue, key string, run func(context.Context) error) {
	t.Helper()
	if err := q.Add(jobs.Job{Kind: kind, Key: key, Run: run}); err != nil {
		t.Fatal(err)
	}
}

func nothing(context.Context) error { return nil }

// Jobs run one after the other in the order they came.
func TestOrder(t *testing.T) {
	q := jobs.New()
	var ran []string
	for i := range 5 {
		key := strconv.Itoa(i)
		add(t, q, key, func(context.Context) error { ran = append(ran, key); return nil })
	}
	if q.Serving() {
		t.Error("serving before Serve")
	}
	serving(t, q)

	until(t, func() bool { return !q.Busy(kind, "4") })
	if want := []string{"0", "1", "2", "3", "4"}; !slices.Equal(ran, want) {
		t.Errorf("ran %v, want %v", ran, want)
	}
	if !q.Serving() {
		t.Error("not serving")
	}
}

func TestFull(t *testing.T) {
	q := jobs.New()
	for i := range jobs.Limit {
		add(t, q, strconv.Itoa(i), nothing)
	}
	if err := q.Add(jobs.Job{Kind: kind, Key: "more", Run: nothing}); !errors.Is(err, jobs.ErrFull) {
		t.Errorf("got %v, want ErrFull", err)
	}
	if q.Busy(kind, "more") {
		t.Error("a refused job counts as waiting")
	}
}

// A key is busy while its job waits or runs, per kind.
func TestBusy(t *testing.T) {
	q := jobs.New()
	started, release := make(chan struct{}), make(chan struct{})
	add(t, q, "a", func(context.Context) error { close(started); <-release; return nil })
	if !q.Busy(kind, "a") || q.Busy(kind, "b") || q.Busy("other", "a") {
		t.Error("busy of a waiting job is wrong")
	}

	serving(t, q)
	<-started
	if !q.Busy(kind, "a") {
		t.Error("a running job is not busy")
	}
	close(release)
	until(t, func() bool { return !q.Busy(kind, "a") })
}

// A failure stays until a new job of the same key comes.
func TestFailure(t *testing.T) {
	q := jobs.New()
	serving(t, q)
	broken := errors.New("broken")

	add(t, q, "a", func(context.Context) error { return broken })
	until(t, func() bool { return !q.Busy(kind, "a") })
	add(t, q, "b", nothing)
	until(t, func() bool { return !q.Busy(kind, "b") })
	if err := q.Err(kind, "a"); !errors.Is(err, broken) {
		t.Errorf("got %v, want broken", err)
	}

	add(t, q, "a", nothing)
	if err := q.Err(kind, "a"); err != nil {
		t.Errorf("after a new job: %v", err)
	}
}

// Ending ctx ends the worker; what it cut short is no failure.
func TestCancel(t *testing.T) {
	q := jobs.New()
	ctx, cancel := context.WithCancel(context.Background())
	started, done := make(chan struct{}), make(chan struct{})
	add(t, q, "a", func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() })
	go func() { q.Serve(ctx); close(done) }()

	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(wait):
		t.Fatal("Serve did not end")
	}
	if q.Serving() || q.Err(kind, "a") != nil {
		t.Errorf("serving %v, err %v", q.Serving(), q.Err(kind, "a"))
	}
}

// A job stopped while it waits for another is over at once.
func TestStopWaiting(t *testing.T) {
	q := jobs.New()
	serving(t, q)
	started, end := make(chan struct{}), make(chan struct{})
	add(t, q, "long", func(context.Context) error { close(started); <-end; return nil })
	<-started
	add(t, q, "a", func(context.Context) error { t.Error("ran though stopped"); return nil })

	q.Stop(kind, "a")
	if q.Busy(kind, "a") {
		t.Error("busy after it was stopped")
	}
	fail := errors.New("no")
	add(t, q, "a", func(context.Context) error { return fail })
	if !q.Busy(kind, "a") || !q.Busy(kind, "long") {
		t.Error("the others are not busy")
	}
	close(end)
	until(t, func() bool { return !q.Busy(kind, "a") })
	if err := q.Err(kind, "a"); !errors.Is(err, fail) {
		t.Errorf("the next one: %v", err)
	}
}

// A stopped job gives its place in the queue back; the others keep theirs.
func TestStopFreesPlace(t *testing.T) {
	q := jobs.New()
	serving(t, q)
	started, end := make(chan struct{}), make(chan struct{})
	add(t, q, "long", func(context.Context) error { close(started); <-end; return nil })
	<-started
	release := sync.OnceFunc(func() { close(end) })
	defer release()
	var ran []string
	note := func(what string) func(context.Context) error {
		return func(context.Context) error { ran = append(ran, what); return nil }
	}
	add(t, q, "first", note("first"))
	for range 2 * jobs.Limit {
		add(t, q, "a", note("stopped"))
		q.Stop(kind, "a")
	}
	for i := range jobs.Limit - 1 {
		add(t, q, "b"+strconv.Itoa(i), note("b"))
	}
	if err := q.Add(jobs.Job{Kind: kind, Key: "more", Run: note("more")}); !errors.Is(err, jobs.ErrFull) {
		t.Errorf("one too many: %v", err)
	}
	release()
	until(t, func() bool { return !q.Busy(kind, "b"+strconv.Itoa(jobs.Limit-2)) })
	if len(ran) != jobs.Limit || ran[0] != "first" || slices.Contains(ran, "stopped") {
		t.Errorf("ran %q", ran)
	}
}

// Stop ends the job that runs and those of its name that wait, not others nor
// one that comes after; none of them has failed.
func TestStop(t *testing.T) {
	q := jobs.New()
	serving(t, q)
	started := make(chan struct{})
	var ran []string
	note := func(what string) func(context.Context) error {
		return func(context.Context) error { ran = append(ran, what); return nil }
	}
	add(t, q, "a", func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() })
	add(t, q, "a", note("stopped while it waits"))
	add(t, q, "b", note("other"))

	<-started
	q.Stop(kind, "a")
	add(t, q, "a", note("after"))
	until(t, func() bool { return !q.Busy(kind, "a") })
	if want := []string{"other", "after"}; !slices.Equal(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if err := q.Err(kind, "a"); err != nil {
		t.Errorf("stopped, but %v", err)
	}
	q.Stop(kind, "nobody")
}

// A failed job is told, one that ends well is not.
func TestOnFail(t *testing.T) {
	q := jobs.New()
	var told atomic.Int32
	q.OnFail(func() { told.Add(1) })
	serving(t, q)

	add(t, q, "good", func(context.Context) error { return nil })
	add(t, q, "bad", func(context.Context) error { return errors.New("no") })
	until(t, func() bool { return !q.Busy(kind, "bad") })
	if n := told.Load(); n != 1 {
		t.Errorf("told %d times", n)
	}
}
