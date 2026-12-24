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

// ErrSame means the files have all the wished tags already.
var ErrSame = errors.New("the tags are like that already")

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

// Written is a new file with content fetched before the preview (lyrics, a
// cover taken out of the tracks).
type Written struct {
	Path    string // below the library
	Content string
}

// Import copies the tracks of one album into the library, then the side
// files, then writes the new files. images is what the copies of tracks
// that have pictures do with them.
func Import(title string, wishes []Wish, sides []Side, written []Written, images model.ImageAction) (model.Change, error) {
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

		before, after := diff(wish.Track.Tags, wish.Tags)
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepCopy,
			From:    wish.Track.Place,
			To:      model.Place{Root: model.RootLibrary, Rel: wish.Path},
			FromSum: wish.Sum,
			Before:  before,
			After:   after,
			Images:  imagesOf(wish, images),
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

// imagesOf is what happens to the pictures of a track: only one that has
// any is told to drop them (E-18).
func imagesOf(wish Wish, images model.ImageAction) model.ImageAction {
	if wish.Track.Pictures == 0 {
		return model.ImagesKeep
	}
	return images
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

	return shelving(folder, []Part{{To: to, Held: held}}), nil
}

// Part is the files of a folder that go to one place.
type Part struct {
	To   model.Place
	Held []Held
}

// Split moves the files of an inbox folder to several folders, each file
// under the same name (E-12). What no part holds stays. Reverse brings
// them back.
func Split(folder string, parts []Part) (model.Change, error) {
	if len(parts) < 2 {
		return model.Change{}, fmt.Errorf("%w: nothing to split in %q", ErrPlan, folder)
	}

	// Compared without case: a file system may treat both as one folder.
	taken := map[string]bool{}
	for _, part := range parts {
		key := strings.ToLower(part.To.String())
		if len(part.Held) == 0 || taken[key] {
			return model.Change{}, fmt.Errorf("%w: no files or two parts for %q", ErrPlan, part.To)
		}
		taken[key] = true
	}
	return shelving(folder, parts), nil
}

// shelving is the change that moves the parts of a folder.
func shelving(folder string, parts []Part) model.Change {
	change := model.Change{
		Kind:   model.ChangeShelve,
		Title:  folder,
		Folder: folder,
		State:  model.StatePlanned,
	}
	for _, part := range parts {
		for _, file := range part.Held {
			change.Steps = append(change.Steps, model.Step{
				Kind:    model.StepMove,
				From:    model.Place{Root: model.RootInbox, Rel: path.Join(folder, file.Name)},
				To:      model.Place{Root: part.To.Root, Rel: path.Join(part.To.Rel, file.Name)},
				FromSum: file.Sum,
			})
		}
	}
	return change
}

// replacedStamp names the folder of the trash a replaced album is put in.
const replacedStamp = "-replaced"

// Replace makes an import also put the library folder it replaces in the
// trash first: every file of it, subfolders included, whatever it is,
// moved to the same name below a folder of the trash (nothing is deleted,
// undo brings them back). The moves come before the copies, so a new file
// may take the place of an old one.
func Replace(imp model.Change, folder string, held []Held, now time.Time) (model.Change, error) {
	if len(held) == 0 {
		return model.Change{}, fmt.Errorf("%w: no files in %q", ErrPlan, folder)
	}

	to := model.Place{Root: model.RootTrash, Rel: path.Join(now.UTC().Format(trashStamp)+replacedStamp, folder)}
	steps := make([]model.Step, 0, len(held)+len(imp.Steps))
	for _, file := range held {
		steps = append(steps, model.Step{
			Kind:    model.StepMove,
			From:    model.Place{Root: model.RootLibrary, Rel: path.Join(folder, file.Name)},
			To:      model.Place{Root: to.Root, Rel: path.Join(to.Rel, file.Name)},
			FromSum: file.Sum,
		})
	}
	imp.Steps = append(steps, imp.Steps...)
	imp.Replaces = folder
	return imp, nil
}

// Clear makes an import also take the originals out of the inbox folder:
// after every copy is written and checked, each file it copied from there
// moves to the trash, unchanged. What it did not copy stays. Reverse brings
// them back first.
func Clear(imp model.Change, folder string, now time.Time) model.Change {
	folder = path.Clean(folder)
	to := InTrash(folder, now)
	for _, step := range imp.Steps {
		if !takesOriginal(step) {
			continue
		}
		name := strings.TrimPrefix(step.From.Rel, folder+"/")
		imp.Steps = append(imp.Steps, model.Step{
			Kind:    model.StepMove,
			From:    step.From,
			To:      model.Place{Root: to.Root, Rel: path.Join(to.Rel, name)},
			FromSum: step.FromSum,
		})
	}
	return imp
}

// Cleared says whether every file the change copies from the inbox leaves
// it too. A preview stored before imports cleared the inbox does not.
func Cleared(change model.Change) bool {
	gone := map[model.Place]bool{}
	for _, step := range change.Steps {
		if Clearing(step) {
			gone[step.From] = true
		}
	}
	return !slices.ContainsFunc(change.Steps, func(step model.Step) bool {
		return takesOriginal(step) && !gone[step.From]
	})
}

// Clearing says whether a step takes an original out of the inbox into the
// trash.
func Clearing(step model.Step) bool {
	return step.Kind == model.StepMove && step.From.Root == model.RootInbox && step.To.Root == model.RootTrash
}

// takesOriginal says whether a step copies a file of the inbox.
func takesOriginal(step model.Step) bool {
	return step.Kind == model.StepCopy && step.From.Root == model.RootInbox
}

// Vacated is the files a replacement or its undo moves out of the
// library, by their names below the folder they leave (the replaced one;
// for the undo, the same folder if the new album came in there); none for
// a change that replaces nothing.
func Vacated(change model.Change) []string {
	if change.Replaces == "" || (change.Kind != model.ChangeImport && change.Kind != model.ChangeUndo) {
		return nil
	}
	var out []string
	for _, step := range change.Steps {
		if step.Kind == model.StepMove && step.From.Root == model.RootLibrary {
			out = append(out, strings.TrimPrefix(step.From.Rel, change.Replaces+"/"))
		}
	}
	return out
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

// Landings are the folders a change of the inbox creates, which must not be
// there before: for a shelve the new places, for its undo the old one. None
// for a change that does something else, e.g. the undo of an import, and
// none for the undo of a split: what stayed may still lie in the old
// folder, so there only each file's place must be free.
func Landings(change model.Change) []model.Place {
	undo := change.Kind == model.ChangeUndo

	// The folder of each step's far end: where its name below the old
	// folder was put (shelve) or comes from (undo).
	var far []model.Place
	for _, step := range change.Steps {
		near, other := step.From, step.To
		if undo {
			near, other = step.To, step.From
		}
		if undo && near.Root != model.RootInbox {
			return nil
		}
		name := strings.TrimPrefix(near.Rel, change.Folder+"/")
		place := model.Place{Root: other.Root, Rel: strings.TrimSuffix(other.Rel, "/"+name)}
		if !slices.Contains(far, place) {
			far = append(far, place)
		}
	}

	switch {
	case !undo:
		return far
	case len(far) != 1:
		return nil
	}
	return []model.Place{{Root: model.RootInbox, Rel: change.Folder}}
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
		Kind:     model.ChangeUndo,
		Title:    change.Title,
		Folder:   change.Folder,
		State:    model.StatePlanned,
		Undoes:   change.ID,
		Replaces: change.Replaces,
		Joins:    change.Joins,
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
	return model.Step{Kind: model.StepMove, From: step.To, To: back, FromSum: step.ToSum, Depth: step.Depth}
}
