package db

import (
	"path/filepath"
	"testing"
)

// A database at 0081 gets the order its changes were carried out in: first
// those of which no end was kept.
func TestOpenOldTurns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0082_turn.sql")
	for _, c := range []struct {
		state string
		ended int
	}{{"applied", 300}, {"applied", 0}, {"applied", 200}, {"undone", 100}, {"planned", 0}, {"applied", 0}} {
		if _, err := old.Exec("INSERT INTO changes (kind, title, folder, state, created, ended) VALUES ('edit', 'T', 'A', ?, 1, ?)", c.state, c.ended); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	turns := func() (out string) {
		t.Helper()
		if err := d.QueryRow("SELECT group_concat(turn, ' ') FROM (SELECT turn FROM changes ORDER BY id)").Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got, want := turns(), "4 1 3 0 0 2"; got != want {
		t.Errorf("turns %s, want %s", got, want)
	}

	// The next one carried out is the last, once.
	for range 2 {
		if _, err := d.Exec("UPDATE changes SET state = 'applied' WHERE id = 5"); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := turns(), "4 1 3 0 5 2"; got != want {
		t.Errorf("turns %s, want %s", got, want)
	}
}
