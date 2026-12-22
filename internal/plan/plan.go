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
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ErrPlan means the wish cannot be carried out.
var ErrPlan = errors.New("cannot plan")

// Wish is a track and what it should become.
type Wish struct {
	Track model.Track
	Sum   string     // hash of the file
	Path  string     // below the library
	Tags  model.Tags // see model.Tags: empty removes, absent keeps
}

// Side is a file that comes along with the tracks (lyrics, cue, log,
// cover): copied byte for byte, its tags untouched.
type Side struct {
	From model.Place
	Sum  string // hash of the file
	Path string // below the library
}

// Written is a new file with content fetched before the preview (lyrics).
type Written struct {
	Path    string // below the library
	Content string
}

// tagComment is the one tag tidying empties (E-18).
const tagComment = "COMMENT"

// Tidy is how far an import cleans the copies in the library (E-18).
type Tidy int

const (
	TidyOff  Tidy = iota // tags and pictures as they are
	TidyTags             // the comment is emptied
	TidyAll              // the comment is emptied, embedded pictures are removed
)

// Import copies the tracks of one album into the library, then the side
// files, then writes the new files.
func Import(title string, wishes []Wish, sides []Side, written []Written, tidy Tidy) (model.Change, error) {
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
	claim := func(file string) error {
		if path.Dir(file) != change.Folder {
			return fmt.Errorf("%w: one album, two folders: %q and %q", ErrPlan, change.Folder, path.Dir(file))
		}
		key := strings.ToLower(file)
		if taken[key] {
			return fmt.Errorf("%w: two files for %q", ErrPlan, file)
		}
		taken[key] = true
		return nil
	}

	for _, wish := range wishes {
		if err := claim(wish.Path); err != nil {
			return model.Change{}, err
		}

		before, after := diff(wish.Track.Tags, tidied(wish.Tags, tidy))
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepCopy,
			From:    wish.Track.Place,
			To:      model.Place{Root: model.RootLibrary, Rel: wish.Path},
			FromSum: wish.Sum,
			Before:  before,
			After:   after,
			Images:  imagesFor(tidy),
		})
	}

	// No tags: the copy is the file itself, checked by its hash.
	for _, side := range sides {
		if err := claim(side.Path); err != nil {
			return model.Change{}, err
		}
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepCopy,
			From:    side.From,
			To:      model.Place{Root: model.RootLibrary, Rel: side.Path},
			FromSum: side.Sum,
		})
	}

	for _, file := range written {
		if err := claim(file.Path); err != nil {
			return model.Change{}, err
		}
		place := model.Place{Root: model.RootLibrary, Rel: file.Path}
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepWrite,
			From:    place,
			To:      place,
			FromSum: model.ContentSum(file.Content),
			Content: file.Content,
		})
	}
	return change, nil
}

// tidied is the wanted tags with the comment emptied when tidying.
func tidied(want model.Tags, tidy Tidy) model.Tags {
	if tidy == TidyOff {
		return want
	}
	out := maps.Clone(want)
	if out == nil {
		out = model.Tags{}
	}
	out[tagComment] = nil
	return out
}

func imagesFor(tidy Tidy) model.ImageAction {
	if tidy == TidyAll {
		return model.ImagesDrop
	}
	return model.ImagesKeep
}

// Held is a file of an inbox folder: its name below the folder and its hash.
type Held struct {
	Name string // with "/", below the folder
	Sum  string // hash of the file
}

// trashStamp names the folder of the trash an inbox folder is put in.
const trashStamp = "20060102-150405"

// Shelve moves every file of an inbox folder, subfolders included, to the
// same name below another folder: in the inbox, or in the trash. Reverse
// brings them back.
func Shelve(folder string, held []Held, to model.Place) (model.Change, error) {
	if len(held) == 0 {
		return model.Change{}, fmt.Errorf("%w: no files in %q", ErrPlan, folder)
	}

	change := model.Change{
		Kind:   model.ChangeShelve,
		Title:  folder,
		Folder: folder,
		State:  model.StatePlanned,
	}
	for _, file := range held {
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepMove,
			From:    model.Place{Root: model.RootInbox, Rel: path.Join(folder, file.Name)},
			To:      model.Place{Root: to.Root, Rel: path.Join(to.Rel, file.Name)},
			FromSum: file.Sum,
		})
	}
	return change, nil
}

// InLane is where an inbox folder lies in another lane of the inbox:
// "preview/Ann - Fog" in "bootleg" is "bootleg/Ann - Fog".
func InLane(folder, lane string) model.Place {
	return model.Place{Root: model.RootInbox, Rel: path.Join(lane, path.Base(folder))}
}

// InTrash is where an inbox folder goes when it is thrown away. The name
// is made from the time, as the number of the change is not known yet: no
// other change takes the folder of the same name in the same second.
func InTrash(folder string, now time.Time) model.Place {
	return model.Place{Root: model.RootTrash, Rel: path.Join(now.UTC().Format(trashStamp)+"-inbox", folder)}
}

// Landing is the folder a change of the inbox moves its files to: for a
// shelve the new place, for its undo the old one. Not ok for a change that
// does something else, e.g. the undo of an import.
func Landing(change model.Change) (place model.Place, ok bool) {
	if len(change.Steps) == 0 {
		return model.Place{}, false
	}
	step := change.Steps[0]
	if change.Kind == model.ChangeUndo {
		return model.Place{Root: step.To.Root, Rel: change.Folder}, step.To.Root == model.RootInbox
	}
	name := strings.TrimPrefix(step.From.Rel, change.Folder+"/")
	return model.Place{Root: step.To.Root, Rel: strings.TrimSuffix(step.To.Rel, "/"+name)}, true
}

// diff returns the tags that change, with their old and new values. Another
// spelling of a wanted tag ("YEAR" next to "DATE") is removed.
func diff(now, want model.Tags) (before, after model.Tags) {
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
	_, after := diff(now, want)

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
// trash, below a name for the change; so is a written file.
func Reverse(change model.Change) model.Change {
	out := model.Change{
		Kind:   model.ChangeUndo,
		Title:  change.Title,
		Folder: change.Folder,
		State:  model.StatePlanned,
		Undoes: change.ID,
	}
	for _, step := range slices.Backward(change.Steps) {
		out.Steps = append(out.Steps, ReverseStep(change, step))
	}
	return out
}

// trashName tells the changes apart, also those of an older database that
// counted from 1 as well.
func trashName(change model.Change) string {
	return fmt.Sprintf("%s-%d", change.Created.UTC().Format("20060102-150405"), change.ID)
}

// ReverseStep is the step that takes one step of a change back.
func ReverseStep(change model.Change, step model.Step) model.Step {
	back := step.From
	if step.Kind == model.StepCopy || step.Kind == model.StepWrite {
		back = model.Place{Root: model.RootTrash, Rel: path.Join(trashName(change), step.To.Rel)}
	}
	return model.Step{Kind: model.StepMove, From: step.To, To: back, FromSum: step.ToSum}
}
