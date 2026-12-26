package repos_test

import (
	"testing"
	"time"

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
// stays quick with a long history, whose steps hold tags. Every tenth change
// stays in the inbox and does not count.
func TestSpeedEnded(t *testing.T) {
	const changes, steps, within = 10_000, 13, 10 * time.Millisecond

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
	_, err = d.Exec(`WITH RECURSIVE s(seq) AS (SELECT 0 UNION ALL SELECT seq + 1 FROM s WHERE seq < ?1 - 1)
		INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after)
		SELECT id, seq, ?2, ?3, id || '/' || seq, iif(id % 10 = 0, ?3, ?4), id || '/' || seq, '', hex(zeroblob(200)), hex(zeroblob(200)) FROM changes, s`,
		steps, model.StepCopy, model.RootInbox, model.RootLibrary)
	if err != nil {
		t.Fatal(err)
	}

	store := repos.NewChanges(d)
	best := time.Hour
	for range 5 {
		start := time.Now()
		n, err := store.Ended()
		best = min(best, time.Since(start))
		if err != nil || n != changes*9/10 {
			t.Fatalf("%d ended, %v", n, err)
		}
	}
	t.Logf("best of 5: %v", best)
	if !raced && best > within {
		t.Errorf("counting took %v, more than %v", best, within)
	}
}
