package repos

import (
	"database/sql/driver"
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

// A connection that replaces a lost one counts anew: the beat moves all the same.
func TestPulseReconnect(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetMaxIdleConns(0) // so the next connection is a new one
	pulse := NewPulse(d)
	defer pulse.Close()

	before, err := pulse.Beat()
	if err != nil {
		t.Fatal(err)
	}
	// Dropped by the driver: the query fails once, then it connects anew.
	_ = pulse.conn.Raw(func(any) error { return driver.ErrBadConn })
	if err := NewMark(d).Set("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := pulse.Beat(); err == nil {
		t.Fatal("the lost connection answers")
	}
	after, err := pulse.Beat()
	if err != nil {
		t.Fatal(err)
	}
	if after == before {
		t.Errorf("written, but the beat stays at %d", after)
	}
}
