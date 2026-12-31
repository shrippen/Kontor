package repos

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// filtered stores changes of many kinds; their numbers are in order of adding.
func filtered(t *testing.T) *Changes {
	t.Helper()
	log := NewChanges(testkit.Database(t))
	add := func(library string, c model.Change) {
		t.Helper()
		c.Created = time.Now()
		if c.State == "" {
			c.State = model.StateApplied
		}
		if _, err := log.Of(library).Add(c); err != nil {
			t.Fatal(err)
		}
	}
	step := func(to model.Root, tags ...string) []model.Step {
		after := model.Tags{}
		for _, name := range tags {
			after[name] = []string{"x"}
		}
		at := model.Place{Root: to, Rel: "a"}
		return []model.Step{{Kind: model.StepWrite, From: at, To: at, After: after}}
	}

	add("", model.Change{Kind: model.ChangeImport, Title: "Ärger – Bob", Folder: "Bob/A\u0308rger"})                             // 1
	add("", model.Change{Kind: model.ChangeEdit, Folder: "Ann/100%_sure", Steps: step(model.RootLibrary, "ALBUM")})              // 2
	add("", model.Change{Kind: model.ChangeEdit, Folder: "Ann/100 sure", Steps: step(model.RootLibrary, "LYRICS")})              // 3
	add("", model.Change{Kind: model.ChangeText, Folder: "Ann/Fog"})                                                             // 4
	add("Books", model.Change{Kind: model.ChangeText, Folder: "Ann/Fog"})                                                        // 5
	add("", model.Change{Kind: model.ChangeShelve, Folder: "auto/bad\xff", Steps: step(model.RootTrash)})                        // 6
	add("", model.Change{Kind: model.ChangeShelve, Folder: "auto/moved", Steps: step(model.RootInbox)})                          // 7
	add("", model.Change{Kind: model.ChangeRemove, Folder: "Ann/Twice"})                                                         // 8
	add("", model.Change{Kind: model.ChangePicture, Folder: "Ann/Fog"})                                                          // 9
	add("", model.Change{Kind: model.ChangeMove, Folder: "new/place", Replaces: "old/place", State: model.StateStuck})           // 10
	add("", model.Change{Kind: model.ChangeImport, Folder: "Cid/Gone", State: model.StateFailed})                                // 11
	add("", model.Change{Kind: model.ChangeEdit, Folder: "Ann/Back", State: model.StateUndone, Steps: step("library", "ALBUM")}) // 12
	add("", model.Change{Kind: model.ChangeUndo, Folder: "x", Undoes: 12})                                                       // 13
	return log
}

func TestBatchesFiltered(t *testing.T) {
	log := filtered(t)
	for _, c := range []struct {
		filter model.ChangeFilter
		want   []int64
	}{
		{model.ChangeFilter{}, []int64{13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}},
		{model.ChangeFilter{Text: "äRGER"}, []int64{1}},
		{model.ChangeFilter{Text: "bob/ÄR"}, []int64{1}}, // one sign finds A with two dots
		{model.ChangeFilter{Text: "100%_"}, []int64{2}},
		{model.ChangeFilter{Text: "%"}, []int64{2}},
		{model.ChangeFilter{Text: "bad"}, []int64{6}},
		{model.ChangeFilter{Text: "old/pl"}, []int64{10}},
		{model.ChangeFilter{Text: "ann/back"}, []int64{13, 12}}, // the undo by what it took back
		{model.ChangeFilter{Sort: model.SortStore}, []int64{11, 1}},
		{model.ChangeFilter{Sort: model.SortTags}, []int64{13, 12, 5, 2}},
		{model.ChangeFilter{Sort: model.SortLyrics}, []int64{4, 3}},
		{model.ChangeFilter{Sort: model.SortPictures}, []int64{9}},
		{model.ChangeFilter{Sort: model.SortMove}, []int64{10}},
		{model.ChangeFilter{Sort: model.SortRemoved}, []int64{8, 6}},
		{model.ChangeFilter{Sort: model.SortInbox}, []int64{7}},
		{model.ChangeFilter{Stand: model.StandFailed}, []int64{11, 10}},
		{model.ChangeFilter{Stand: model.StandUndone}, []int64{12}},
		{model.ChangeFilter{Text: "cid", Sort: model.SortStore, Stand: model.StandFailed}, []int64{11}},
		{model.ChangeFilter{Text: "cid", Sort: model.SortTags}, nil},
	} {
		list, err := log.Batches(c.filter, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []int64
		for _, b := range list {
			got = append(got, b.Newest)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.filter, got, c.want)
		}
	}

	page, err := log.Batches(model.ChangeFilter{Sort: model.SortTags}, 2, 2)
	if err != nil || len(page) != 2 || page[0].Newest != 5 || page[1].Newest != 2 {
		t.Errorf("second page: %v %+v", err, page)
	}
}

// Of a run one change that fits is enough: it is counted whole and samples
// those that fit.
func TestBatchesPartOfRun(t *testing.T) {
	log := NewChanges(testkit.Database(t))
	for _, name := range []string{"Uno", "Due", "Tre"} {
		c := model.Change{Kind: model.ChangeMove, State: model.StateApplied, Folder: name, Run: 1, Created: time.Now()}
		if _, err := log.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	f := model.ChangeFilter{Text: "due"}
	list, err := log.Batches(f, 9, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%d of %d, newest %d", list[0].Hits, list[0].Total, list[0].Newest); len(list) != 1 || got != "1 of 3, newest 3" {
		t.Errorf("got %s of %d", got, len(list))
	}

	some, err := log.Samples(f, []model.Batch{list[0].Batch}, 9)
	if err != nil || len(some[list[0].Batch]) != 1 || some[list[0].Batch][0].Folder != "Due" {
		t.Errorf("samples: %v %+v", err, some)
	}
}
