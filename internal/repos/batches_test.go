package repos

import (
	"fmt"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// runsAmong stores two runs of two libraries among other changes and lists the
// batches.
func runsAmong(t *testing.T) (*Changes, []model.BatchSum) {
	t.Helper()
	log := NewChanges(testkit.Database(t))
	add := func(library string, kind model.ChangeKind, run, undoes int64, state model.ChangeState) int64 {
		t.Helper()
		id, err := log.Of(library).Add(model.Change{Kind: kind, State: state, Run: run, Undoes: undoes, Folder: "x", Created: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	one := add("Novels", model.ChangeMove, 1, 0, model.StateUndone)                                                     // 1
	add("", model.ChangeImport, 0, 0, model.StateApplied)                                                               // 2
	add("Novels", model.ChangeMove, 1, 0, model.StateFailed)                                                            // 3
	add("Plays", model.ChangeMove, 1, 0, model.StateStuck)                                                              // 4: run 1 of another library
	add("Novels", model.ChangeMove, 1, 0, model.StateApplied)                                                           // 5
	add("", model.ChangeEdit, 0, 0, model.StatePlanned)                                                                 // 6: a preview
	add("", model.ChangeUndo, 0, 2, model.StateRunning)                                                                 // 7
	add("Novels", model.ChangeUndo, 0, one, model.StateApplied)                                                         // 8
	add("Novels", model.ChangeUndo, 0, add("Novels", model.ChangeMove, 1, 0, model.StateApplied), model.StateReverting) // 9, 10

	list, err := log.Batches(model.ChangeFilter{}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	return log, list
}

// A run is one line wherever its changes lie among others, and what took them
// back is another; each says how its changes stand.
func TestBatches(t *testing.T) {
	log, list := runsAmong(t)
	got := ""
	for _, b := range list {
		got += fmt.Sprintf("%d %s/%d %v %s: %d = %d done %d undone %d failed %d stuck %d busy\n", b.Newest, b.Library, b.Run, b.Back, b.Kind, b.Total, b.Done, b.Undone, b.Failed, b.Stuck, b.Busy)
	}
	const want = `10 Novels/1 true move: 2 = 1 done 0 undone 0 failed 0 stuck 1 busy
9 Novels/1 false move: 4 = 2 done 1 undone 1 failed 0 stuck 0 busy
7 /0 false import: 1 = 0 done 0 undone 0 failed 0 stuck 1 busy
4 Plays/1 false move: 1 = 0 done 0 undone 0 failed 1 stuck 0 busy
2 /0 false import: 1 = 1 done 0 undone 0 failed 0 stuck 0 busy
`
	if got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if page, err := log.Batches(model.ChangeFilter{}, 2, 1); err != nil || len(page) != 2 || page[0].Newest != 9 || page[1].Newest != 7 {
		t.Errorf("a page: %v %+v", err, page)
	}
}

// A run lists its changes, and shows those first that do not stand.
func TestOfBatch(t *testing.T) {
	log, list := runsAmong(t)
	run := list[1].Batch
	if ids, err := log.OfBatch(run, 2, 1); err != nil || fmt.Sprint(ids) != "[5 3]" {
		t.Errorf("of the run: %v %v", ids, err)
	}
	if ids, err := log.OfBatch(list[0].Batch, 9, 0); err != nil || fmt.Sprint(ids) != "[10 8]" {
		t.Errorf("of what went back: %v %v", ids, err)
	}
	some, err := log.Samples(model.ChangeFilter{}, []model.Batch{run, list[0].Batch}, 3)
	if err != nil {
		t.Fatal(err)
	}
	ids := ""
	for _, c := range some[run] {
		ids += fmt.Sprint(c.ID, " ")
	}
	if ids != "3 1 9 " || len(some[list[0].Batch]) != 2 || len(some) != 2 {
		t.Errorf("samples: %s %+v", ids, some)
	}
}

// Writers names, for each folder of the changes asked for, the newest that
// stands: one that failed or an undo does not.
func TestWriters(t *testing.T) {
	log := NewChanges(testkit.Database(t))
	add := func(folder, replaces string, kind model.ChangeKind, state model.ChangeState) int64 {
		t.Helper()
		id, err := log.Add(model.Change{Kind: kind, Folder: folder, Replaces: replaces, State: state})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := add("Ann/Fog", "Ann/x", model.ChangeImport, model.StateApplied)
	second := add("Ann/Sea", "", model.ChangeImport, model.StateApplied)
	taken := add("Ann/y", "Ann/x", model.ChangeImport, model.StateApplied)
	add("Ann/Fog", "", model.ChangeEdit, model.StateFailed)
	add("Ann/Sea", "", model.ChangeUndo, model.StateApplied)
	add("Ann/other", "", model.ChangeImport, model.StateApplied)

	got, err := log.Writers([]int64{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if got["Ann/x"] != taken || got["Ann/Fog"] != first || got["Ann/Sea"] != second || got["Ann/other"] != 0 {
		t.Errorf("%v", got)
	}
}

// The changes of a run that need the owner come first, however many went back
// after them.
func TestSampleOrder(t *testing.T) {
	log := NewChanges(testkit.Database(t))
	states := []model.ChangeState{model.StateFailed, model.StateStuck, model.StateApplied, model.StateRunning, model.StateUndone, model.StateUndone, model.StateUndone}
	for i, state := range states {
		if _, err := log.Add(model.Change{Kind: model.ChangeMove, Run: 1, State: state, Folder: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	run := model.Batch{Run: 1}
	some, err := log.Samples(model.ChangeFilter{}, []model.Batch{run}, 5)
	got := ""
	for _, c := range some[run] {
		got += c.Folder
	}
	if err != nil || got != "10365" {
		t.Errorf("%v %s", err, got)
	}
}
