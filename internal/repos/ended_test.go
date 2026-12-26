package repos_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A change counts unless all its steps stay outside the library; an undo
// counts as what it takes back.
func TestEndedCounts(t *testing.T) {
	library := model.Place{Root: model.RootLibrary, Rel: "A/1.jpg"}
	outside := model.Place{Root: model.RootArtists, Rel: "1.jpg"}
	store := repos.NewChanges(testkit.Database(t))
	add := func(kind model.ChangeKind, undoes int64, from, to model.Place) int64 {
		id, err := store.Add(model.Change{Kind: kind, Title: "t", Folder: "A", State: model.StateApplied, Undoes: undoes,
			Steps: []model.Step{{Kind: model.StepMove, From: from, To: to}}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	// Not counted: a shelve, a picture of an artist and their undos.
	shelve := add(model.ChangeShelve, 0, outside, outside)
	add(model.ChangeUndo, shelve, outside, outside)
	portrait := add(model.ChangePicture, 0, outside, outside)
	add(model.ChangeUndo, portrait, outside, outside)

	// Counted: what reaches the library, and the undo of it.
	add(model.ChangePicture, 0, library, outside)
	imported := add(model.ChangeImport, 0, outside, library)
	add(model.ChangeUndo, imported, library, outside)
	add(model.ChangeEdit, 0, library, library)
	// A change without steps counts, whatever its kind.
	if _, err := store.Add(model.Change{Kind: model.ChangeShelve, Folder: "A", State: model.StateApplied}); err != nil {
		t.Fatal(err)
	}

	if n, err := store.Ended(); err != nil || n != 5 {
		t.Errorf("%d ended, %v", n, err)
	}
}

// The count of ended changes is asked by every page of the upkeep list: it
// stays quick with a long history, whose steps hold tags, for it does not read
// through them: it costs the same with one step a change as with many. Every
// tenth change stays in the inbox and does not count.
func TestSpeedEnded(t *testing.T) {
	const changes, steps = 100, 13

	d := testkit.Database(t)
	_, err := d.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?1)
		INSERT INTO changes (id, library, kind, title, folder, state, created) SELECT i, ?2, ?3, 't', 'A/' || i, ?4, 0 FROM n`,
		changes, model.MusicLibrary, model.ChangeImport, model.StateApplied)
	if err == nil {
		_, err = d.Exec("UPDATE changes SET kind = ? WHERE id % 10 = 0", model.ChangeShelve)
	}
	if err != nil {
		t.Fatal(err)
	}
	store := repos.NewChanges(d)
	work := vmSteps(t, d)

	// cost is what one count takes, after adding the steps from seq to end.
	cost := func(seq, end int) int {
		t.Helper()
		_, err := d.Exec(`WITH RECURSIVE s(seq) AS (SELECT ?1 UNION ALL SELECT seq + 1 FROM s WHERE seq < ?2 - 1)
			INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after)
			SELECT id, seq, ?3, ?4, id || '/' || seq, iif(id % 10 = 0, ?4, ?5), id || '/' || seq, '', '', '' FROM changes, s`,
			seq, end, model.StepCopy, model.RootInbox, model.RootLibrary)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := store.Ended(); err != nil || n != changes*9/10 {
			t.Fatalf("%d ended, %v", n, err)
		}
		return *work
	}

	if one, many := cost(0, 1), cost(1, steps); one == 0 || many != one {
		t.Errorf("counting took %d VM steps with one step a change, %d with %d", one, many, steps)
	}
}

// vmSteps tells what the last statement of d cost, in steps of SQLite's
// machine: the same on every computer. All goes through one connection.
func vmSteps(t *testing.T, d *sql.DB) *int {
	t.Helper()
	d.SetMaxOpenConns(1)
	conn, err := d.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	n := new(int)
	err = conn.Raw(func(c any) error {
		return c.(driver.Conn).Raw().Trace(sqlite3.TRACE_PROFILE, func(_ sqlite3.TraceEvent, stmt, _ any) error {
			*n = stmt.(*sqlite3.Stmt).Status(sqlite3.STMTSTATUS_VM_STEP, true)
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}
