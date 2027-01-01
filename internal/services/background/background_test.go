package background_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"kontor/internal/services/background"
)

// Work started before Serve has a ctx that nothing ends.
func TestBeforeServe(t *testing.T) {
	var group background.Group
	var err error
	group.Start(func(ctx context.Context) { err = ctx.Err() })
	group.End()
	if err != nil {
		t.Errorf("%v", err)
	}
}

// Serve ends the work by its ctx and returns only once that is done.
func TestServe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var group background.Group
		ctx, stop := context.WithCancel(t.Context())
		served := make(chan struct{})
		go func() {
			group.Serve(ctx)
			close(served)
		}()
		synctest.Wait()

		release := make(chan struct{})
		var ended error
		group.Start(func(ctx context.Context) {
			<-ctx.Done()
			ended = ctx.Err()
			<-release
		})
		stop()
		synctest.Wait()
		select {
		case <-served:
			t.Fatal("Serve returned while work ran")
		default:
		}

		close(release)
		<-served
		if ended == nil {
			t.Error("the work got another ctx")
		}
	})
}

// After End nothing starts.
func TestAfterEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var group background.Group
		group.End()
		ran := false
		group.Start(func(context.Context) { ran = true })
		synctest.Wait()
		if ran {
			t.Error("work started after End")
		}
	})
}

// Starting while End runs: whatever started has ended when End returns.
func TestStartWhileEnding(t *testing.T) {
	var group background.Group
	var began, done atomic.Int64
	var callers sync.WaitGroup
	for range 100 {
		callers.Go(func() {
			group.Start(func(context.Context) {
				began.Add(1)
				done.Add(1)
			})
		})
	}
	group.End()
	left := done.Load()
	callers.Wait()
	if began.Load() != left || done.Load() != left {
		t.Errorf("%d began, %d had ended with End", began.Load(), left)
	}
}
