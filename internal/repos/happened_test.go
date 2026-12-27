package repos_test

import (
	"reflect"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// What ended within a time is named once per folder; an import taken back, a
// preview and other kinds that went well are not.
func TestHappened(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	add := func(library string, kind model.ChangeKind, folder, title string, state model.ChangeState) {
		t.Helper()
		on := log.Of(library)
		id, err := on.Add(model.Change{Kind: kind, Folder: folder, Title: title, State: model.StatePlanned, Created: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if state == model.StatePlanned {
			return
		}
		if err := on.SetState(id, state, ""); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().Truncate(time.Second)
	add("", model.ChangeImport, "Ann/Fog", "Fog", model.StateApplied)
	add("", model.ChangeImport, "Ann/Fog", "Fog", model.StateApplied)
	add("", model.ChangeImport, "Ann/Gone", "Gone", model.StateUndone)
	add("", model.ChangeImport, "Ann/Plan", "Plan", model.StatePlanned)
	add("", model.ChangeEdit, "Ann/Edit", "Edit", model.StateApplied)
	add("", model.ChangeShelve, "auto/Mist", "auto/Mist", model.StateFailed)
	add("Novels", model.ChangeImport, "Bob/Sea", "Sea", model.StateApplied)
	end := time.Now().Add(2 * time.Second)

	got, err := log.Happened(start, end)
	if err != nil {
		t.Fatal(err)
	}
	want := model.Happened{Albums: []string{"Fog"}, Books: []string{"Sea"}, Failed: []string{"Mist"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}

	for name, span := range map[string][2]time.Time{"before": {start.Add(-time.Hour), start}, "after": {end, end.Add(time.Hour)}} {
		if got, err := log.Happened(span[0], span[1]); err != nil || !reflect.DeepEqual(got, model.Happened{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
