package jobs_test

import (
	"context"
	"slices"
	"testing"

	"kontor/internal/services/jobs"
)

// List tells what runs and what waits, and nothing of what is over.
func TestList(t *testing.T) {
	q := jobs.New()
	if got := q.List(); len(got) != 0 {
		t.Error(got)
	}
	began, end := make(chan struct{}), make(chan struct{})
	add(t, q, "a", func(context.Context) error { close(began); <-end; return nil })
	add(t, q, "b", nothing)
	serving(t, q)
	<-began

	want := []jobs.Listed{{Kind: kind, Key: "a", Running: true}, {Kind: kind, Key: "b"}}
	if got := q.List(); !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
	close(end)
	until(t, func() bool { return !q.Busy(kind, "b") })
	if got := q.List(); len(got) != 0 {
		t.Errorf("after all: %v", got)
	}
}
