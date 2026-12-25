package inbox

import (
	"context"
	"testing"
	"time"

	"kontor/internal/files/watch"
)

// A folder is searched once nothing was written to it for as long as the
// rules say, not before (E-06); auto imports it no earlier either.
func TestQuietIsARule(t *testing.T) {
	w := newMix(t)
	const later = "preview/Later"
	w.write(t, later+"/01.flac")
	current, err := w.holding(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	written := current[later].Changed

	w.rules.Quiet = 40 * time.Second
	for _, c := range []struct {
		after time.Duration
		want  bool
	}{{35 * time.Second, false}, {45 * time.Second, true}} {
		if err := w.Pass(context.Background(), written.Add(c.after), OnlySearch); err != nil {
			t.Fatal(err)
		}
		found, err := w.matches.All()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := found[later]; ok != c.want {
			t.Errorf("searched %v after the last write: %v, want %v", c.after, ok, c.want)
		}
		if got := settled(current[later], current, written.Add(c.after), w.rules.Quiet); got != c.want {
			t.Errorf("settled %v after the last write: %v, want %v", c.after, got, c.want)
		}
	}
}

// The running server waits as long as the rules say and the margin: no
// fixed time (the default would take 35 s), nor the margin alone.
func TestWatchWaitsQuiet(t *testing.T) {
	t.Parallel() // it only waits
	w := newMix(t)
	w.rules.Quiet = 2 * time.Second
	const first, later = "preview/First", "preview/Later"
	w.write(t, first+"/01.flac")
	time.Sleep(w.rules.Quiet + 100*time.Millisecond) // quiet at the start

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { w.Watch(ctx, OnlySearch); close(stopped) }()
	defer func() { cancel(); <-stopped }()

	// The pass at the start finds the first folder; the second one comes
	// after it, so only the wait after a write can find it.
	w.await(t, first)
	time.Sleep(time.Second)
	written := time.Now()
	w.write(t, later+"/01.flac")
	w.await(t, later)
	if took, want := time.Since(written), w.rules.Quiet+watch.Margin; took < want {
		t.Errorf("searched %v after the write, want at least %v", took, want)
	}
}

// await waits until a search of the folder is stored, less than 35 s.
func (w mixWorld) await(t *testing.T, folder string) {
	t.Helper()
	const limit = 30 * time.Second
	for start := time.Now(); time.Since(start) < limit; time.Sleep(50 * time.Millisecond) {
		found, err := w.matches.All()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := found[folder]; ok {
			return
		}
	}
	t.Fatalf("%s not searched within %v", folder, limit)
}
