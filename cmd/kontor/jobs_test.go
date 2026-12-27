package main

import (
	"testing"

	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// Read-only, the jobs that write wait in the journal; else they are taken.
func TestRestoreJobs(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		folders := testkit.Folders(t)
		config(t, folders, readOnly)
		a, err := open()
		if err != nil {
			t.Fatal(err)
		}
		defer a.db.Close()
		journal := repos.NewJobs(a.db)
		for _, queue := range []string{changesQueue, followsQueue} {
			if _, err := journal.Add(queue, "history.undo", "1", []byte("{}")); err != nil {
				t.Fatal(err)
			}
		}

		a.restoreJobs()

		if got, want := a.queue.Busy("history.undo", "1"), !readOnly; got != want {
			t.Errorf("read-only %v: waits %v", readOnly, got)
		}
		rows, err := journal.List(changesQueue)
		if err != nil || len(rows) != 1 {
			t.Errorf("read-only %v: %v %v", readOnly, rows, err)
		}
		// No undo comes to the queue of those watched: its row is dropped.
		if rows, err = journal.List(followsQueue); err != nil || len(rows) != 0 {
			t.Errorf("read-only %v: follows %v %v", readOnly, rows, err)
		}
	}
}
