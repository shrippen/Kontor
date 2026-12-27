package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"kontor/internal/services/jobs"
)

// A job that failed is listed with its error until a new one of its key comes.
func TestFailures(t *testing.T) {
	q := jobs.New()
	broke := errors.New("broke")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go q.Serve(ctx)

	if err := q.Add(jobs.Job{Kind: kind, Key: "a", Run: func(context.Context) error { return broke }}); err != nil {
		t.Fatal(err)
	}
	for q.Busy(kind, "a") {
		time.Sleep(time.Millisecond)
	}
	if got := q.Failures(); len(got) != 1 || got[0].Kind != kind || !errors.Is(got[0].Err, broke) {
		t.Errorf("%v", got)
	}
}
