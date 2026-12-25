package repos_test

import (
	"maps"
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// Only a change that did take files out of a folder counts.
func TestTaken(t *testing.T) {
	const folder = "prepare/x"
	in := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
	other, trash := model.Place{Root: model.RootInbox, Rel: "preview/x/1.flac"}, model.Place{Root: model.RootTrash, Rel: "t/1.flac"}

	for name, c := range map[string]struct {
		state    model.ChangeState
		from, to model.Place
		want     map[string]int
	}{
		"applied":           {model.StateApplied, in, trash, map[string]int{folder: 1}},
		"running":           {model.StateRunning, in, trash, map[string]int{folder: 1}},
		"planned":           {model.StatePlanned, in, trash, map[string]int{}},
		"failed":            {model.StateFailed, in, trash, map[string]int{}},
		"taken back":        {model.StateUndone, in, trash, map[string]int{}},
		"nothing taken out": {model.StateApplied, other, in, map[string]int{}},
	} {
		t.Run(name, func(t *testing.T) {
			d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			changes := repos.NewChanges(d)
			step := model.Step{Kind: model.StepMove, From: c.from, To: c.to}
			if _, err := changes.Add(model.Change{Kind: model.ChangeShelve, Title: "A", Folder: "A", State: c.state, Steps: []model.Step{step}}); err != nil {
				t.Fatal(err)
			}

			if got, err := changes.Taken([]string{folder}); err != nil || !maps.Equal(got, c.want) {
				t.Errorf("taken %v %v, want %v", got, err, c.want)
			}
		})
	}
}
