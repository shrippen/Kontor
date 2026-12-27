package main

import (
	"testing"
	"time"
)

// A second copy whose disk hangs holds up the first only once, and is not
// begun again until it ended.
func TestMirrorHangs(t *testing.T) {
	stuck := make(chan struct{})
	begun := make(chan struct{}, 9)
	late := make(chan struct{}, 9)
	m := mirror{wait: time.Millisecond, late: func() { late <- struct{}{} }, copy: func() { begun <- struct{}{}; <-stuck }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3 {
			m.run()
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the backup hangs")
	}
	if <-begun; len(begun) != 0 {
		t.Errorf("begun %d times more", len(begun))
	}

	close(stuck)
	select {
	case <-late:
	case <-time.After(5 * time.Second):
		t.Fatal("its end is not told")
	}
	for deadline := time.Now().Add(5 * time.Second); len(begun) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never begun again")
		}
		m.run()
	}
}
