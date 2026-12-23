package change_test

import (
	"testing"
	"time"
)

// A run that only reads keeps changes out, and they keep it out, though it
// does not touch the library.
func TestStill(t *testing.T) {
	w := newWorld(t)
	reading, begun, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- w.good().Still(func() error {
			close(begun)
			<-reading
			return nil
		})
	}()
	<-begun

	changed := make(chan struct{})
	go w.good().Alone(func() error { close(changed); return nil })
	select {
	case <-changed:
		t.Error("a change ran meanwhile")
	case <-time.After(100 * time.Millisecond):
	}
	close(reading)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-changed
}
