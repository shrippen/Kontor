package jobs_test

import (
	"context"
	"errors"
	"testing"

	"kontor/internal/services/jobs"
)

// What is worked out is kept until the beat or the question changes; a page
// does not wait for work that goes on.
func TestOnce(t *testing.T) {
	q := jobs.New()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go q.Serve(ctx)

	var once jobs.Once[int]
	var beat int64
	var worked int
	get := func(ask string) int {
		t.Helper()
		out, err := once.Get(q, func() (int64, error) { return beat, nil }, kind, ask, func() (int, error) {
			worked++
			return worked, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if a, b := get("a"), get("a"); a != 1 || b != 1 {
		t.Errorf("not kept: %d, %d", a, b)
	}
	if got := get("b"); got != 2 {
		t.Errorf("another question: %d", got)
	}
	beat++
	if got := get("b"); got != 3 {
		t.Errorf("after a write: %d", got)
	}

	held := make(chan struct{})
	defer close(held)
	for range 2 { // the second page finds the work of the first
		_, err := once.Get(q, func() (int64, error) { return beat, nil }, kind, "slow", func() (int, error) {
			<-held
			return 0, nil
		})
		if !errors.Is(err, jobs.ErrCounting) {
			t.Error("the page waits:", err)
		}
	}
	if n := len(q.List()); n != 1 {
		t.Errorf("%d jobs for one answer", n)
	}
}
