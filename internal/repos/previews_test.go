package repos_test

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// Read for many folders at once, a preview is cleared where plan.Cleared says so.
func TestPreviews(t *testing.T) {
	changes := repos.NewChanges(testkit.Database(t))
	made := map[string]model.Change{}
	for _, folder := range []string{"preview/old", "preview/new"} {
		change := model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StatePlanned, Title: folder, Folder: "Ann/X", Created: time.Unix(1700000000, 0)}
		for _, name := range []string{"/1.flac", "/2.flac"} {
			change.Steps = append(change.Steps, model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: folder + name}, To: lib("Ann/X" + name)})
		}
		if folder == "preview/new" {
			change = plan.Clear(change, folder, time.Unix(1700000000, 0))
		}
		id, err := changes.Add(change)
		if err != nil {
			t.Fatal(err)
		}
		change.ID = id
		made[folder] = change
	}

	states, previews, err := changes.Previews([]string{"preview/old", "preview/new", "preview/none"})
	if err != nil || len(states) != 0 || len(previews) != 2 {
		t.Fatalf("%v %+v %v", states, previews, err)
	}
	for folder, change := range made {
		want := model.Preview{ID: change.ID, Created: change.Created, Cleared: plan.Cleared(change)}
		if got := previews[folder]; got.ID != want.ID || !got.Created.Equal(want.Created) || got.Cleared != want.Cleared {
			t.Errorf("%s: %+v, want %+v", folder, got, want)
		}
		if id, err := changes.Planned(folder); err != nil || id != change.ID {
			t.Errorf("%s: planned %d, %v", folder, id, err)
		}
	}
}

func lib(rel string) model.Place { return model.Place{Root: model.RootLibrary, Rel: rel} }
