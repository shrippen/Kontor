package inbox

import (
	"context"
	"testing"
	"time"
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
