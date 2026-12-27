package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The newest change that touched a folder says what lies there; the undo of
// a trash or a move leads back to what was there before it.
func TestTriedByNewestChange(t *testing.T) {
	const folder = "auto/x"
	in, library := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}, model.Place{Root: model.RootLibrary, Rel: "A/1.flac"}
	trash, lane := model.Place{Root: model.RootTrash, Rel: "t/1.flac"}, model.Place{Root: model.RootInbox, Rel: "preview/x/1.flac"}
	type did struct {
		kind     model.ChangeKind
		state    model.ChangeState
		undoes   int64
		from, to model.Place
	}
	const applied, undone = model.StateApplied, model.StateUndone
	imported := did{model.ChangeImport, applied, 0, in, trash}
	takenBack := did{model.ChangeImport, undone, 0, in, trash}
	oldImport := did{model.ChangeImport, applied, 0, in, library}
	trashed := did{model.ChangeShelve, applied, 0, in, trash}
	restored := did{model.ChangeShelve, undone, 0, in, trash}
	undoOf := func(id int64) did { return did{model.ChangeUndo, applied, id, trash, in} }

	for name, c := range map[string]struct {
		did   []did
		id    int64
		state model.ChangeState
	}{
		"nothing":                                {nil, 0, ""},
		"imported":                               {[]did{imported}, 0, ""},
		"imported before O-7":                    {[]did{oldImport}, 1, applied},
		"running":                                {[]did{{model.ChangeImport, model.StateRunning, 0, in, trash}}, 1, model.StateRunning},
		"failed":                                 {[]did{{model.ChangeImport, model.StateFailed, 0, in, trash}}, 1, model.StateFailed},
		"taken back":                             {[]did{takenBack, undoOf(1)}, 1, undone},
		"taken back after another was trashed":   {[]did{takenBack, trashed, undoOf(1)}, 1, undone},
		"taken back after another was imported":  {[]did{takenBack, imported, undoOf(1)}, 1, undone},
		"taken back, then trashed":               {[]did{takenBack, undoOf(1), trashed}, 0, ""},
		"taken back, trash undone after another": {[]did{takenBack, undoOf(1), restored, imported, undoOf(3)}, 1, undone},
		"old import, trash undone":               {[]did{oldImport, restored, undoOf(2)}, 1, applied},
		"imported, another back from the trash":  {[]did{imported, restored, undoOf(2)}, 3, undone},
		"never imported, back from the trash":    {[]did{restored, undoOf(1)}, 2, undone},
		"moved here by hand":                     {[]did{takenBack, undoOf(1), trashed, {model.ChangeShelve, applied, 0, lane, in}}, 0, ""},
		"a move here undone":                     {[]did{{model.ChangeShelve, undone, 0, lane, in}, {model.ChangeUndo, applied, 1, in, lane}}, 0, ""},
		"a move away undone":                     {[]did{{model.ChangeShelve, undone, 0, in, lane}, {model.ChangeUndo, applied, 1, lane, in}}, 2, undone},
		"taken back, moved away and back":        {[]did{takenBack, undoOf(1), {model.ChangeShelve, undone, 0, in, lane}, {model.ChangeUndo, applied, 3, lane, in}}, 1, undone},
		"taken back, trash stuck":                {[]did{takenBack, undoOf(1), {model.ChangeShelve, model.StateStuck, 0, in, trash}}, 3, model.StateStuck},
		"taken back, trash not yet repaired":     {[]did{takenBack, undoOf(1), {model.ChangeShelve, model.StateReverting, 0, in, trash}}, 3, model.StateReverting},
		"taken back, trash failed":               {[]did{takenBack, undoOf(1), {model.ChangeShelve, model.StateFailed, 0, in, trash}}, 1, undone},
		"trash stuck, older import taken back":   {[]did{takenBack, {model.ChangeShelve, model.StateStuck, 0, in, trash}, undoOf(1)}, 2, model.StateStuck},
		"undo running":                           {[]did{imported, {model.ChangeUndo, model.StateRunning, 1, trash, in}}, 2, model.StateRunning},
	} {
		t.Run(name, func(t *testing.T) {
			d := testkit.Database(t)
			changes := repos.NewChanges(d)
			for _, e := range c.did {
				step := model.Step{Kind: model.StepMove, From: e.from, To: e.to}
				if _, err := changes.Add(model.Change{Kind: e.kind, Title: "A", Folder: "A", State: e.state, Undoes: e.undoes, Steps: []model.Step{step}}); err != nil {
					t.Fatal(err)
				}
			}

			id, state, err := changes.Tried(folder)
			if err != nil || id != c.id || state != c.state {
				t.Errorf("tried %d %q %v, want %d %q", id, state, err, c.id, c.state)
			}
			states, err := changes.TriedStates([]string{folder, "auto/x0"})
			if err != nil || states[folder] != c.state || (len(states) == 1) != (c.id != 0) {
				t.Errorf("states %v %v", states, err)
			}
		})
	}
}

// A book moved to another lane and back is as before; music waits for the
// owner, see "a move away undone" above.
func TestTriedBookMovedBack(t *testing.T) {
	const folder = "auto/Books/x"
	here, lane := model.Place{Root: model.RootInbox, Rel: folder + "/1.m4b"}, model.Place{Root: model.RootInbox, Rel: "preview/Books/x/1.m4b"}
	changes := repos.NewChanges(testkit.Database(t)).Of("Books")
	for _, change := range []model.Change{
		{Kind: model.ChangeShelve, State: model.StateUndone, Steps: []model.Step{{Kind: model.StepMove, From: here, To: lane}}},
		{Kind: model.ChangeUndo, State: model.StateApplied, Undoes: 1, Steps: []model.Step{{Kind: model.StepMove, From: lane, To: here}}},
	} {
		if _, err := changes.Add(change); err != nil {
			t.Fatal(err)
		}
	}

	if id, state, err := changes.Tried(folder); err != nil || id != 0 {
		t.Errorf("tried %d %q %v, want 0", id, state, err)
	}
}

// Names need not be UTF-8: the changes of such a folder are found all the same.
func TestTriedOddName(t *testing.T) {
	const folder = "auto/Caf\xe9"
	changes := repos.NewChanges(testkit.Database(t))
	step := model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"},
		To: model.Place{Root: model.RootLibrary, Rel: "A/1.flac"}}
	id, err := changes.Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "A", Folder: "A", State: model.StatePlanned, Steps: []model.Step{step}})
	if err != nil {
		t.Fatal(err)
	}

	states, previews, err := changes.Previews([]string{folder})
	if err != nil || previews[folder].ID != id || len(states) != 0 {
		t.Errorf("preview: %v %v %v", states, previews, err)
	}
	if err := changes.SetState(id, model.StateFailed, ""); err != nil {
		t.Fatal(err)
	}
	if held, state, err := changes.Tried(folder); err != nil || held != id || state != model.StateFailed {
		t.Errorf("tried: %d %q %v", held, state, err)
	}
}
