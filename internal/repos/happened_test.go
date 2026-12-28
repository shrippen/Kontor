package repos_test

import (
	"path"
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

// An import that completes or replaces an album brings no new one.
func TestHappenedNotNew(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	start := time.Now().Truncate(time.Second)
	applied(t, log, model.Change{Folder: "Ann/Fog"}, model.StateApplied)
	applied(t, log, model.Change{Folder: "Ann/Part", Joins: []string{"1.flac"}}, model.StateApplied)
	applied(t, log, model.Change{Folder: "Ann/Better", Replaces: "Ann/Better"}, model.StateApplied)

	got, err := log.Happened(start, time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Fog"}; !reflect.DeepEqual(got.Albums, want) {
		t.Errorf("new: %q", got.Albums)
	}
	if !reflect.DeepEqual(got.Completed, []string{"Part"}) || !reflect.DeepEqual(got.Replaced, []string{"Better"}) {
		t.Errorf("%+v", got)
	}
}

// An import that failed and then went well is named once, as what came of it.
func TestHappenedLastOutcome(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	start := time.Now().Truncate(time.Second)
	applied(t, log, model.Change{Folder: "Ann/Fog"}, model.StateFailed)
	applied(t, log, model.Change{Folder: "Ann/Fog"}, model.StateApplied)
	applied(t, log, model.Change{Folder: "Ann/Gone"}, model.StateFailed)
	applied(t, log, model.Change{Folder: "Ann/Gone"}, model.StateUndone)

	got, err := log.Happened(start, time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := (model.Happened{Albums: []string{"Fog"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// A later change of a new album that failed does not hide that it is new.
func TestHappenedNewThenFailed(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	start := time.Now().Truncate(time.Second)
	applied(t, log, model.Change{Folder: "Ann/Fog"}, model.StateApplied)
	id, err := log.Add(model.Change{Kind: model.ChangeEdit, Folder: "Ann/Fog", Title: "Fog", State: model.StatePlanned, Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.SetState(id, model.StateFailed, ""); err != nil {
		t.Fatal(err)
	}

	got, err := log.Happened(start, time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := (model.Happened{Albums: []string{"Fog"}, Failed: []string{"Fog"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// An import that failed after one that went well is named beside it.
func TestHappenedThenImportFailed(t *testing.T) {
	log := repos.NewChanges(testkit.Database(t))
	start := time.Now().Truncate(time.Second)
	applied(t, log, model.Change{Folder: "Ann/Fog"}, model.StateApplied)
	applied(t, log, model.Change{Folder: "Ann/Fog", Replaces: "Ann/Fog"}, model.StateFailed)
	applied(t, log, model.Change{Folder: "Ann/Part", Joins: []string{"1.flac"}}, model.StateApplied)
	applied(t, log, model.Change{Folder: "Ann/Part", Joins: []string{"2.flac"}}, model.StateFailed)

	got, err := log.Happened(start, time.Now().Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := (model.Happened{Albums: []string{"Fog"}, Completed: []string{"Part"}, Failed: []string{"Fog", "Part"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// applied is an import of a folder, titled like it, that reached a state; an
// undone one was applied first.
func applied(t *testing.T, log *repos.Changes, change model.Change, state model.ChangeState) {
	t.Helper()
	change.Kind, change.Title, change.State = model.ChangeImport, path.Base(change.Folder), model.StatePlanned
	change.Created = time.Now()
	id, err := log.Add(change)
	if err != nil {
		t.Fatal(err)
	}
	if state == model.StateUndone {
		if err := log.SetState(id, model.StateApplied, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := log.SetState(id, state, ""); err != nil {
		t.Fatal(err)
	}
}

// An album of the catalogue is named as its change is: album, then artist.
func TestHappenedNames(t *testing.T) {
	d := testkit.Database(t)
	if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Title: "Fog", Artist: "Ann"}}}); err != nil {
		t.Fatal(err)
	}
	log := repos.NewChanges(d)
	start := time.Now().Truncate(time.Second)
	id, err := log.Add(model.Change{Kind: model.ChangeImport, Folder: "Ann/Fog", Title: "Fog – Ann", State: model.StatePlanned, Created: start})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.SetState(id, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}

	got, err := log.Happened(start, time.Now().Add(2*time.Second))
	if err != nil || !reflect.DeepEqual(got.Albums, []string{"Fog – Ann"}) {
		t.Errorf("got %v, %v", got.Albums, err)
	}
}
