package repos_test

import (
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The content of a write step comes back as it went in.
func TestStepContent(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	const content = "[00:01.00]grüße\n\"quoted\"\n\x00\xff\xfe" // any bytes
	place := model.Place{Root: model.RootLibrary, Rel: "A/One/1.lrc"}
	changes := repos.NewChanges(d)
	id, err := changes.Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "A", Folder: "A/One", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepWrite, From: place, To: place, FromSum: model.ContentSum(content), Content: content},
			{Kind: model.StepMove, From: place, To: model.Place{Root: model.RootTrash, Rel: "x"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	shown, err := changes.Get(id)
	if err != nil || shown.Steps[0].Content != "" {
		t.Errorf("get loads content: %+v %v", shown, err)
	}
	got, err := changes.Full(id)
	if err != nil || len(got.Steps) != 2 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if got.Steps[0].Content != content || got.Steps[0].Kind != model.StepWrite {
		t.Errorf("content %q", got.Steps[0].Content)
	}
	if got.Steps[1].Content != "" {
		t.Errorf("other step has content %q", got.Steps[1].Content)
	}
}

// Whether a copy step drops the pictures comes back as it went in.
func TestStepImages(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	from := model.Place{Root: model.RootInbox, Rel: "a/1.flac"}
	to := model.Place{Root: model.RootLibrary, Rel: "A/One/1.flac"}
	changes := repos.NewChanges(d)
	id, err := changes.Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "A", Folder: "A/One", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepCopy, From: from, To: to, Images: model.ImagesDrop},
			{Kind: model.StepCopy, From: from, To: to},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := changes.Get(id)
	if err != nil || len(got.Steps) != 2 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if got.Steps[0].Images != model.ImagesDrop || got.Steps[1].Images != model.ImagesKeep {
		t.Errorf("images %q and %q", got.Steps[0].Images, got.Steps[1].Images)
	}
}

// The folder a change replaces comes back, and it counts as the folder
// of the change: busy while the change is unfinished, and a later change
// of it blocks the undo; one of an unrelated folder does not.
func TestChangeReplaces(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	changes := repos.NewChanges(d)
	add := func(folder, replaces string, state model.ChangeState) model.Change {
		t.Helper()
		change := model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, Title: folder, Folder: folder, Replaces: replaces, State: state}
		var err error
		if change.ID, err = changes.Add(change); err != nil {
			t.Fatal(err)
		}
		return change
	}

	first := add("B/New", "A/Old", model.StateRunning)
	if got, err := changes.Get(first.ID); err != nil || got.Replaces != "A/Old" {
		t.Errorf("replaces %q %v", got.Replaces, err)
	}
	for folder, want := range map[string]int64{"B/New": first.ID, "A/Old": first.ID, "C/Other": 0} {
		if id, _, err := changes.FolderBusy(folder); err != nil || id != want {
			t.Errorf("%s busy %d %v, want %d", folder, id, err, want)
		}
	}

	if err := changes.SetState(first.ID, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]bool{"A/Old": true, "B/New": true, "C/Other": false} {
		second := add(folder, "", model.StateApplied)
		later, err := changes.Later(first)
		if err != nil || (later == second.ID) != want {
			t.Errorf("later change of %s: %d %v, want it %v", folder, later, err, want)
		}
		if err := changes.SetState(second.ID, model.StateUndone, ""); err != nil {
			t.Fatal(err)
		}
	}

	// A later replacement of the folder this one wrote blocks too.
	third := add("D/Newer", "B/New", model.StateApplied)
	if later, err := changes.Later(first); err != nil || later != third.ID {
		t.Errorf("later replacement: %d %v, want %d", later, err, third.ID)
	}
}

// TriedStates gives for each folder what Tried gives: the newest import
// that began, none for a planned one or one a later shelve took away.
func TestTriedStates(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	changes := repos.NewChanges(d)
	add := func(kind model.ChangeKind, folder string, state model.ChangeState) {
		t.Helper()
		step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "A/1.flac"}}
		_, err := changes.Add(model.Change{Kind: kind, Origin: model.OriginOwner, Title: "A", Folder: "A", State: state, Steps: []model.Step{step}})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(model.ChangeImport, "a/applied", model.StateApplied)
	add(model.ChangeImport, "a/planned", model.StatePlanned)
	add(model.ChangeImport, "a/undone", model.StateApplied)
	add(model.ChangeImport, "a/undone", model.StateUndone)
	add(model.ChangeImport, "a/shelved", model.StateApplied)
	// An import that cleared the folder frees it, also from the ones before;
	// a running or taken back one does not.
	clears := func(folder string, state model.ChangeState) {
		t.Helper()
		from := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
		steps := []model.Step{{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "t/1.flac"}}}
		_, err := changes.Add(model.Change{Kind: model.ChangeImport, Title: "A", Folder: "A", State: state, Steps: steps})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(model.ChangeImport, "a/cleared", model.StateUndone)
	clears("a/cleared", model.StateApplied)
	clears("a/clearing", model.StateRunning)
	clears("a/restored", model.StateUndone)
	add(model.ChangeShelve, "a/shelved", model.StateApplied)

	// Names around "a/applied/" in the order of the index are other folders.
	for _, near := range []string{"a/applied!", "a/applied.", "a/applied0"} {
		add(model.ChangeImport, near, model.StateFailed)
	}

	folders := []string{"a/applied", "a/applied!", "a/applied.", "a/applied0", "a/planned", "a/undone", "a/shelved", "a/none", "a/app", "a/cleared", "a/clearing", "a/restored"}
	got, err := changes.TriedStates(folders)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		_, want, err := changes.Tried(folder)
		if err != nil || got[folder] != want {
			t.Errorf("%s: %q, want %q (%v)", folder, got[folder], want, err)
		}
	}
	if got["a/applied"] != model.StateApplied || got["a/applied0"] != model.StateFailed || got["a/undone"] != model.StateUndone ||
		got["a/clearing"] != model.StateRunning || got["a/restored"] != model.StateUndone || len(got) != 7 {
		t.Errorf("got %v", got)
	}
}

// An import taken back after a later change emptied the folder counts
// again: its files are what lies there now. Emptied once more, it does not.
func TestTriedAfterLateUndo(t *testing.T) {
	const folder = "auto/x"
	for _, emptying := range []model.ChangeKind{model.ChangeShelve, model.ChangeImport} {
		d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		changes := repos.NewChanges(d)
		in, trash := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}, model.Place{Root: model.RootTrash, Rel: "t/1.flac"}
		add := func(kind model.ChangeKind, state model.ChangeState, undoes int64, from, to model.Place) int64 {
			t.Helper()
			id, err := changes.Add(model.Change{Kind: kind, Title: "A", Folder: "A", State: state, Undoes: undoes, Steps: []model.Step{{Kind: model.StepMove, From: from, To: to}}})
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		expect := func(when string, want int64) {
			t.Helper()
			id, _, err := changes.Tried(folder)
			states, manyErr := changes.TriedStates([]string{folder})
			if id != want || (len(states) == 1) != (want != 0) || err != nil || manyErr != nil {
				t.Errorf("%s, %s: tried %d, want %d; states %v (%v %v)", emptying, when, id, want, states, err, manyErr)
			}
		}

		first := add(model.ChangeImport, model.StateUndone, 0, in, trash)
		add(emptying, model.StateApplied, 0, in, trash)
		expect("emptied", 0)
		add(model.ChangeUndo, model.StateApplied, first, trash, in)
		expect("taken back", first)
		add(emptying, model.StateApplied, 0, in, trash)
		expect("emptied again", 0)
	}
}
