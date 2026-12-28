package repos_test

import (
	"database/sql"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// endedAt stores an applied change of a folder that ended at that second.
func endedAt(t *testing.T, d *sql.DB, folder string, ended int64) model.Change {
	t.Helper()
	change := model.Change{Kind: model.ChangeEdit, Title: "Fog", Folder: folder, State: model.StateApplied, Created: time.Unix(1, 0)}
	var err error
	if change.ID, err = repos.NewChanges(d).Add(change); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE changes SET ended = ? WHERE id = ?", ended, change.ID); err != nil {
		t.Fatal(err)
	}
	return change
}

// Which of two changes is the later one tells their end: a preview may be
// carried out long after a newer one. Within a second the number tells.
func TestLaterByEnd(t *testing.T) {
	for name, c := range map[string]struct{ first, second int64 }{ // when they ended
		"in order":            {100, 200},
		"old preview at last": {200, 100},
		"same second":         {100, 100},
		"end not kept":        {0, 0},
	} {
		d := testkit.Database(t)
		first, second := endedAt(t, d, "Ann/Fog", c.first), endedAt(t, d, "Ann/Fog", c.second)
		endedAt(t, d, "Ann/Sea", 300)
		below, top := first, second
		if c.first > c.second {
			below, top = second, first
		}

		log := repos.NewChanges(d)
		if got, err := log.Later(below); err != nil || got != top.ID {
			t.Errorf("%s: later than %d: %d %v, want %d", name, below.ID, got, err, top.ID)
		}
		if got, err := log.Later(top); err != nil || got != 0 {
			t.Errorf("%s: later than %d: %d %v, want none", name, top.ID, got, err)
		}
		for _, ids := range [][]int64{{first.ID, second.ID}, {top.ID}, {below.ID}} {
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
		INSERT INTO changes (id, kind, title, folder, state, created, ended) SELECT i, 'edit', 'T', 'A/' || i, 'applied', i, i FROM n`); err != nil {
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
