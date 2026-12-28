package repos_test

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// stored is a planned change of a folder.
func stored(t *testing.T, log *repos.Changes, folder string) model.Change {
	t.Helper()
	change := model.Change{Kind: model.ChangeEdit, Title: "Fog", Folder: folder, State: model.StatePlanned, Created: time.Unix(1, 0)}
	var err error
	if change.ID, err = log.Add(change); err != nil {
		t.Fatal(err)
	}
	return change
}

// Which of two changes is the later one tells the order they were carried out
// in: a preview may wait longer than a newer one, and a clock may be wrong.
func TestLaterByTurn(t *testing.T) {
	const clock = "UPDATE changes SET ended = 1000 - turn WHERE turn > 0"
	for name, c := range map[string]struct {
		oldLast bool
		since   string // what became of the times
	}{
		"in order":            {},
		"old preview at last": {oldLast: true},
		"clock set back":      {since: clock},
		"both":                {oldLast: true, since: clock},
		"end not known":       {oldLast: true, since: "UPDATE changes SET ended = 0"},
	} {
		d := testkit.Database(t)
		log := repos.NewChanges(d)
		below, top := stored(t, log, "Ann/Fog"), stored(t, log, "Ann/Fog")
		if c.oldLast {
			below, top = top, below
		}
		for _, change := range []model.Change{below, top, stored(t, log, "Ann/Sea")} {
			if err := log.SetState(change.ID, model.StateApplied, ""); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := d.Exec(c.since); err != nil {
			t.Fatal(err)
		}

		if got, err := log.Later(below); err != nil || got != top.ID {
			t.Errorf("%s: later than %d: %d %v, want %d", name, below.ID, got, err, top.ID)
		}
		if got, err := log.Later(top); err != nil || got != 0 {
			t.Errorf("%s: later than %d: %d %v, want none", name, top.ID, got, err)
		}
		for _, ids := range [][]int64{{below.ID, top.ID}, {top.ID}, {below.ID}} {
			if got, err := log.Writers(ids); err != nil || got["Ann/Fog"] != top.ID {
				t.Errorf("%s: writers of %v: %v %v, want %d", name, ids, got, err, top.ID)
			}
		}
	}
}

// A long history does not slow it down: a page may ask for each of its lines.
func TestSpeedLater(t *testing.T) {
	const allowed = 5 * time.Millisecond

	d := testkit.Database(t)
	if _, err := d.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20000)
		INSERT INTO changes (id, kind, title, folder, state, created) SELECT i, 'edit', 'T', 'A/' || i, 'applied', i FROM n`); err != nil {
		t.Fatal(err)
	}
	log, best := repos.NewChanges(d), time.Hour
	for range 5 {
		start := time.Now()
		if got, err := log.Later(model.Change{ID: 1, Folder: "A/1"}); err != nil || got != 0 {
			t.Fatal(got, err)
		}
		best = min(best, time.Since(start))
	}
	if !raced && best > allowed {
		t.Errorf("took %v", best)
	}
}
