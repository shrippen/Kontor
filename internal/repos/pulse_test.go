package repos

import (
	"path/filepath"
	"testing"

	"kontor/internal/db"
)

// The beat stays while nothing is written, and moves with a write of this
// program or of another one on the same file.
func TestPulse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	other, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	pulse := NewPulse(d)
	defer pulse.Close()

	beat := func() int64 {
		t.Helper()
		out, err := pulse.Beat()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	last := beat()
	if now := beat(); now != last {
		t.Errorf("nothing was written: %d, then %d", last, now)
	}
	for i, store := range []*Mark{NewMark(d), NewMark(other), NewMark(d)} {
		if err := store.Set(string(rune('a' + i))); err != nil {
			t.Fatal(err)
		}
		now := beat()
		if now == last {
			t.Errorf("write %d: the beat stays at %d", i, now)
		}
		last = now
	}

	if err := pulse.Close(); err != nil {
		t.Error(err)
	}
	beat()
}
