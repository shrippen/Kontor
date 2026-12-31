package repos_test

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

func endAt(t *testing.T, d *sql.DB, id int64, ended int) {
	t.Helper()
	if _, err := d.Exec("UPDATE changes SET ended = ? WHERE id = ?", ended, id); err != nil {
		t.Fatal(err)
	}
}

// The history goes by the end of a change, by its preview where none is kept,
// and by the number within a second: page by page nothing comes twice or lacks.
func TestHistoryByEnd(t *testing.T) {
	d := testkit.Database(t)
	log := repos.NewChanges(d)
	add := func(created, ended int, run int64) int64 {
		id, err := log.Add(model.Change{Kind: model.ChangeEdit, State: model.StateApplied, Folder: "Ann/Fog", Run: run, Created: time.Unix(int64(created), 0)})
		if err != nil {
			t.Fatal(err)
		}
		endAt(t, d, id, ended)
		return id
	}
	late := add(10, 900, 0)                           // 1: planned first, ended last
	before := add(500, 0, 0)                          // 2: no end kept
	same := add(20, 500, 0)                           // 3: the same second as 2
	first, second := add(30, 800, 7), add(40, 100, 7) // 4, 5: a run

	var got []int64
	for offset := range 4 {
		page, err := log.Batches(model.ChangeFilter{}, 1, offset)
		if err != nil || len(page) != 1 {
			t.Fatal(page, err)
		}
		got = append(got, page[0].Newest)
	}
	if want := []int64{late, first, same, before}; !slices.Equal(got, want) {
		t.Errorf("batches %v, want %v", got, want)
	}

	run := model.Batch{Run: 7}
	if ids, err := log.OfBatch(run, 9, 0); err != nil || !slices.Equal(ids, []int64{first, second}) {
		t.Errorf("of the run %v %v", ids, err)
	}
	some, err := log.Samples(model.ChangeFilter{}, []model.Batch{run}, 9)
	if err != nil || len(some[run]) != 2 || some[run][0].ID != first {
		t.Errorf("samples %+v %v", some[run], err)
	}
	if ids, err := log.OfFolder("Ann/Fog"); err != nil || !slices.Equal(ids, []int64{late, first, same, before, second}) {
		t.Errorf("of the folder %v %v", ids, err)
	}
}

// A book came in when its import ended, not when that was planned.
func TestArrivedByEnd(t *testing.T) {
	d := testkit.Database(t)
	id, err := repos.NewChanges(d).Of("novels").Add(model.Change{Kind: model.ChangeImport, State: model.StateApplied, Folder: "Ann/Fog", Created: time.Unix(10, 0)})
	if err != nil {
		t.Fatal(err)
	}
	endAt(t, d, id, 900)
	got, err := repos.NewBooks(d, "novels").Arrived()
	if err != nil || got["Ann/Fog"].Unix() != 900 {
		t.Errorf("arrived %v %v", got, err)
	}
}
