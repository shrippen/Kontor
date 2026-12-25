package testkit

import (
	"os"
	"os/signal"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// leaseHeld is how long the holder of a lease takes to give it back.
const leaseHeld = 200 * time.Millisecond

// Lease takes a write lease on the file, as a file server does, and gives it
// back a moment after somebody else opens it.
func Lease(t *testing.T, path string) {
	t.Helper()
	file, err := os.Open(path)
	check(t, err)
	t.Cleanup(func() { _ = file.Close() })
	broken, done, gone := make(chan os.Signal, 1), make(chan struct{}), make(chan struct{})
	signal.Notify(broken, unix.SIGIO)
	t.Cleanup(func() { signal.Stop(broken) })
	if _, err := unix.FcntlInt(file.Fd(), unix.F_SETLEASE, unix.F_WRLCK); err != nil {
		t.Skip("no leases here:", err)
	}
	go func() {
		defer close(gone)
		select {
		case <-broken:
			time.Sleep(leaseHeld)
			_, _ = unix.FcntlInt(file.Fd(), unix.F_SETLEASE, unix.F_UNLCK)
		case <-done:
		}
	}()
	// Before the file is closed: cleanups run last first.
	t.Cleanup(func() {
		close(done)
		<-gone
	})
}
