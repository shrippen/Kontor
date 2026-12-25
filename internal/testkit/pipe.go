package testkit

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// patience is how long Within lets a step take that must not wait on a pipe.
const patience = 20 * time.Second

// Pipe makes a named pipe, and the folders above it. Who opens it to read
// waits without end; nobody lets him go.
func Pipe(t *testing.T, path string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o755))
	check(t, syscall.Mkfifo(path, 0o644))
}

// Within runs fn and ends the test if it still waits after a while: an open
// pipe holds its reader without end.
func Within(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(patience):
		t.Fatal("still waiting after " + patience.String())
	}
}
