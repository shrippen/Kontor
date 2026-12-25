package repos_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// history is an invented one, written by hand: through Add it would take minutes.
type history struct {
	t            *testing.T
	change, step *sql.Stmt
}

// add stores an applied change with steps for so many files: from one folder to the other.
func (h history) add(kind model.ChangeKind, folder, replaces string, files int, step model.StepKind, from, to model.Place) model.Change {
	h.t.Helper()
	res, err := h.change.Exec(model.MusicLibrary, kind, folder, folder, model.StateApplied, 0, replaces)
	if err != nil {
		h.t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		h.t.Fatal(err)
	}
	for seq := range files {
		name := fmt.Sprintf("/%02d.m4b", seq)
		if _, err := h.step.Exec(id, seq, step, from.Root, from.Rel+name, to.Root, to.Rel+name); err != nil {
			h.t.Fatal(err)
		}
	}
	return model.Change{ID: id, Kind: kind, Folder: folder, Replaces: replaces}
}

// invented fills a new database in one transaction.
func invented(t *testing.T, fill func(history)) *repos.Changes {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	change, err := tx.Prepare("INSERT INTO changes (library, kind, title, folder, state, created, replaces) VALUES (?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		t.Fatal(err)
	}
	step, err := tx.Prepare("INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after) VALUES (?, ?, ?, ?, ?, ?, ?, '', 'null', 'null')")
	if err != nil {
		t.Fatal(err)
	}
	fill(history{t: t, change: change, step: step})
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return repos.NewChanges(d)
}

func lib(rel string) model.Place { return model.Place{Root: model.RootLibrary, Rel: rel} }

// quick asks and wants no change to be named, soon. The limit is far above what it takes,
// and far below what reading all steps for each import takes.
func quick(t *testing.T, changes *repos.Changes, back []model.Change) {
	t.Helper()
	const limit = time.Second
	start := time.Now()
	got, err := changes.Newer(back)
	took := time.Since(start)
	if err != nil || got != 0 {
		t.Errorf("change %d, %v, want none", got, err)
	}
	if took > limit {
		t.Errorf("took %s", took)
	}
}

// The question before an undo is quick, however long the history.
func TestNewerQuick(t *testing.T) {
	skipRaced(t)
	const files = 12
	var imported, moved model.Change
	changes := invented(t, func(h history) {
		moved = h.add(model.ChangeMove, "Ann/New", "Ann/Old", 1, model.StepMove, lib("Ann/Old"), lib("Ann/New"))
		for i := range 1000 {
			folder := fmt.Sprintf("Bob/%d", i)
			imported = h.add(model.ChangeImport, folder, "", files, model.StepCopy, model.Place{Root: model.RootInbox, Rel: folder}, lib(folder))
		}
		for i := range 2000 {
			folder := fmt.Sprintf("Cat/%d", i)
			h.add(model.ChangeEdit, folder, "", files, model.StepMove, lib(folder), model.Place{Root: model.RootTrash, Rel: folder})
		}
	})

	// Music: the files do not decide, so there is nothing to ask.
	quick(t, changes, []model.Change{imported})
	// A move far from all.
	quick(t, changes, []model.Change{moved})
}

// Even when all imports lay where a run took its books from.
func TestNewerQuickNear(t *testing.T) {
	skipRaced(t)
	const books, files = 3000, 4
	var moves []model.Change
	changes := invented(t, func(h history) {
		for i := range books {
			folder := fmt.Sprintf("Ann/%d", i)
			h.add(model.ChangeImport, folder, "", files, model.StepCopy, model.Place{Root: model.RootInbox, Rel: folder}, lib(folder))
		}
		for i := range books {
			from, to := fmt.Sprintf("Ann/%d", i), fmt.Sprintf("Dan/%d", i)
			moves = append(moves, h.add(model.ChangeMove, to, from, files, model.StepMove, lib(from), lib(to)))
		}
	})

	quick(t, changes, moves)
}
