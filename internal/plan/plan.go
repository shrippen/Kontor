// Package plan turns "state now" and "state wanted" into the steps of a
// change, and a change into its reverse. Pure.
package plan

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ErrPlan means the wish cannot be carried out.
var ErrPlan = errors.New("cannot plan")

// Wish is a track and what it should become.
type Wish struct {
	Track model.Track
	Path  string     // below the library
	Tags  model.Tags // see model.Tags: empty removes, absent keeps
}

// Import copies the tracks of one album into the library.
func Import(title string, wishes []Wish) (model.Change, error) {
	if len(wishes) == 0 {
		return model.Change{}, fmt.Errorf("%w: no tracks", ErrPlan)
	}

	change := model.Change{
		Kind:   model.ChangeImport,
		Title:  title,
		Folder: path.Dir(wishes[0].Path),
		State:  model.StatePlanned,
	}

	// Compared without case: a file system may treat both as one file.
	taken := map[string]bool{}
	for _, wish := range wishes {
		if path.Dir(wish.Path) != change.Folder {
			return model.Change{}, fmt.Errorf("%w: one album, two folders: %q and %q", ErrPlan, change.Folder, path.Dir(wish.Path))
		}
		key := strings.ToLower(wish.Path)
		if taken[key] {
			return model.Change{}, fmt.Errorf("%w: two tracks for %q", ErrPlan, wish.Path)
		}
		taken[key] = true

		before, after := Diff(wish.Track.Tags, wish.Tags)
		change.Steps = append(change.Steps, model.Step{
			Kind:   model.StepCopy,
			From:   wish.Track.Place,
			To:     model.Place{Root: model.RootLibrary, Rel: wish.Path},
			Size:   wish.Track.Size,
			Before: before,
			After:  after,
		})
	}
	return change, nil
}

// Diff returns the tags that change, with their old and new values. Another
// spelling of a wanted tag ("YEAR" next to "DATE") is removed.
func Diff(now, want model.Tags) (before, after model.Tags) {
	before, after = model.Tags{}, model.Tags{}

	for name, values := range want {
		if !slices.Equal(now[name], values) {
			before[name], after[name] = now[name], values
		}
	}
	for name, values := range now {
		norm := wrkit.NormKey(name)
		if _, wanted := want[norm]; wanted && norm != name {
			before[name], after[name] = values, nil
		}
	}
	return before, after
}

// Merge returns the tags a file has after the wish.
func Merge(now, want model.Tags) model.Tags {
	_, after := Diff(now, want)

	out := maps.Clone(now)
	if out == nil {
		out = model.Tags{}
	}
	for name, values := range after {
		if len(values) == 0 {
			delete(out, name)
			continue
		}
		out[name] = values
	}
	return out
}

// Reverse takes a change back: last step first. A copied file goes to the
// trash, below the number of the change.
func Reverse(change model.Change) model.Change {
	out := model.Change{
		Kind:   model.ChangeUndo,
		Title:  change.Title,
		Folder: change.Folder,
		State:  model.StatePlanned,
		Undoes: change.ID,
	}
	for _, step := range slices.Backward(change.Steps) {
		out.Steps = append(out.Steps, ReverseStep(change.ID, step))
	}
	return out
}

// ReverseStep is the step that takes one step of change id back.
func ReverseStep(id int64, step model.Step) model.Step {
	switch step.Kind {
	case model.StepCopy:
		trash := model.Place{Root: model.RootTrash, Rel: path.Join(fmt.Sprint(id), step.To.Rel)}
		return model.Step{Kind: model.StepMove, From: step.To, To: trash, Before: step.After}
	case model.StepMove:
		return model.Step{Kind: model.StepMove, From: step.To, To: step.From, Before: step.Before}
	default:
		return model.Step{Kind: model.StepTags, From: step.To, To: step.From, Before: step.After, After: step.Before}
	}
}
