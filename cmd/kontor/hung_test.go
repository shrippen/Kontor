package main

import (
	"testing"
	"time"
)

// A repair that hangs with its disk holds up no start, but the end waits for it.
func TestRepairFirst(t *testing.T) {
	a, stuck, done := &app{}, make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		a.repairFirst(time.Millisecond, func() error { <-stuck; return nil })
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the start hangs")
	}
	close(stuck)
	a.running.Wait()

	repaired := false
	a.repairFirst(time.Minute, func() error { repaired = true; return nil })
	if !repaired {
		t.Error("the pages came before the repair")
	}
}
