package watch

import (
	"context"
	"testing"
	"time"
)

// pace runs the work at start, once after a burst of changes has settled,
// and on its beat.
func TestPace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{})
	runs := make(chan time.Time, 10)
	go pace(ctx, changes, 200*time.Millisecond, time.Hour, func() { runs <- time.Now() })

	<-runs // at start
	burst := time.Now()
	for range 3 {
		changes <- struct{}{}
		time.Sleep(50 * time.Millisecond)
	}
	ran := <-runs
	if waited := ran.Sub(burst); waited < 300*time.Millisecond {
		t.Errorf("ran %v after the burst began, before it settled", waited)
	}
	select {
	case <-runs:
		t.Error("ran twice for one burst")
	case <-time.After(400 * time.Millisecond):
	}
}

// A beat during the wait after a change does not drop the run that
// waits for the folder to be quiet.
func TestPaceBeatInWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{})
	runs := make(chan time.Time, 10)
	go pace(ctx, changes, 300*time.Millisecond, 250*time.Millisecond, func() { runs <- time.Now() })

	<-runs // at start
	time.Sleep(100 * time.Millisecond)
	changed := time.Now()
	changes <- struct{}{}

	deadline := time.After(time.Second)
	for {
		select {
		case ran := <-runs:
			if d := ran.Sub(changed); d >= 290*time.Millisecond && d < 360*time.Millisecond {
				return
			}
		case <-deadline:
			t.Fatal("no run once the change settled")
		}
	}
}

// Stopped before it starts, pace looks no more.
func TestPaceStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pace(ctx, nil, time.Hour, time.Hour, func() { t.Error("looked after the stop") })
}

// A folder written just before the start is not quiet at the first look, and
// no write tells of it: pace looks again after the wait, not at the next beat.
func TestPaceAfterStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := make(chan time.Time, 10)
	go pace(ctx, nil, 100*time.Millisecond, time.Hour, func() { runs <- time.Now() })

	<-runs // at start
	select {
	case <-runs:
	case <-time.After(2 * time.Second):
		t.Fatal("no second look once the folder is quiet")
	}
	select {
	case <-runs:
		t.Error("looked a third time")
	case <-time.After(300 * time.Millisecond):
	}
}
