package change

import (
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// TagKind says what a change does to one tag.
type TagKind string

const (
	TagNew     TagKind = "new"     // the file had none
	TagRemoved TagKind = "removed" // the file loses it
	TagChanged TagKind = "changed" // another value
)

// TagView is one tag a step changes; Was and Will join several values
// with "; ".
type TagView struct {
	Name string
	Was  string
	Will string
	Kind TagKind
	// Values is how many values Will has; 0 when neither Was nor Will has
	// several.
	Values int
}

// StepView is one step as the command line and the pages show it.
type StepView struct {
	Kind model.StepKind
	From string // "" for a write step and an edited file
	To   string
	// Edited is a file of the library that gets other tags where it lies.
	Edited bool
	// Written is a new file with content of its own, not a copy.
	Written bool
	// Trashes says the step puts a file of the library in the trash: the
	// album it replaces.
	Trashes bool
	// Original says the step takes an imported file of the inbox, or a file
	// of the library before its tags are edited, to the trash; a preview
	// counts these, see Originals.
	Original bool
	// DropsImages says the copy loses the pictures embedded in it (E-18).
	DropsImages bool
	// KeepsImages says the new file is a cover taken out of the tracks,
	// whose embedded pictures stay.
	KeepsImages bool
	Tags        []TagView // by name
}

// View turns the steps of a change into what is shown: the one place that
// decides how a change reads.
func View(c model.Change) []StepView {
	drops := slices.ContainsFunc(c.Steps, func(step model.Step) bool { return step.Images == model.ImagesDrop })
	out := make([]StepView, 0, len(c.Steps))
	for _, step := range c.Steps {
		view := StepView{Kind: step.Kind, From: step.From.String(), To: step.To.String()}
		// A new file has no source to show.
		if step.Kind == model.StepWrite {
			view.From, view.Written = "", true
			view.KeepsImages = model.IsCover(step.To.Rel) && !drops
		}
		inPlace := c.Kind == model.ChangeEdit || c.Kind == model.ChangePicture
		if inPlace && step.Kind == model.StepCopy {
			view.From, view.Edited = "", true
		}
		view.DropsImages = step.Images == model.ImagesDrop
		view.Original = original(c.Kind, step)
		view.Trashes = step.Kind == model.StepMove && step.From.Root == model.RootLibrary && step.To.Root == model.RootTrash
		for _, name := range slices.Sorted(maps.Keys(step.After)) {
			if c.Library != model.MusicLibrary && slices.Equal(step.Before[name], step.After[name]) {
				continue // written to be sure, see plan.Book
			}
			view.Tags = append(view.Tags, tagView(name, step.Before[name], step.After[name]))
		}
		out = append(out, view)
	}
	return out
}

// original says whether a step only clears a source away, see
// StepView.Original. Of new pictures the old ones are listed, the tracks
// copied back are not.
func original(kind model.ChangeKind, step model.Step) bool {
	moved := step.Kind == model.StepMove
	switch kind {
	case model.ChangeImport:
		return plan.Clearing(step)
	case model.ChangeEdit:
		return moved
	case model.ChangePicture:
		return moved && !model.PictureExts[strings.ToLower(path.Ext(step.From.Rel))]
	}
	return false
}

// Originals splits what a preview lists from the originals it only counts:
// they would be a second line per file.
func Originals(steps []StepView) (listed []StepView, originals int) {
	for _, step := range steps {
		if step.Original {
			originals++
			continue
		}
		listed = append(listed, step)
	}
	return listed, originals
}

func tagView(name string, before, after []string) TagView {
	view := TagView{Name: name, Was: strings.Join(before, "; "), Will: strings.Join(after, "; "), Kind: TagChanged}
	if len(before) > 1 || len(after) > 1 {
		view.Values = len(after)
	}
	switch {
	case view.Will == "":
		view.Kind = TagRemoved
	case view.Was == "":
		view.Kind = TagNew
	}
	return view
}

// Album says which album a change is for: the album and its artist from
// the tags it writes, else its title.
func Album(c model.Change) string {
	if len(c.Steps) == 0 {
		return ""
	}
	tags := Wanted(c)
	album, artist := strings.Join(tags[model.TagAlbum], "; "), strings.Join(tags[model.TagAlbumArtist], "; ")
	switch {
	case album == "":
		return c.Title
	case artist == "":
		return album
	}
	return album + " – " + artist
}

// Wanted is the tags the first file of a change that gets any is given
// (the album's own); the moves of a replaced album come first and have none.
func Wanted(c model.Change) model.Tags {
	for _, step := range c.Steps {
		if step.Kind == model.StepCopy {
			return step.After
		}
	}
	return nil
}

// Summary tells an edit of tags briefly: what happens to all files alike once,
// the rest file by file. Together they are each change of each file.
type Summary struct {
	Files  []string
	Common []TagView  // done to each of several Files
	Apart  []StepView // the files with more than Common, without it
}

// Summed makes the Summary of an edit from its steps, see Originals.
func Summed(steps []StepView) Summary {
	var out Summary
	times := map[TagView]int{}
	for _, step := range steps {
		out.Files = append(out.Files, step.To)
		for _, tag := range step.Tags {
			times[tag]++
		}
	}
	if len(steps) == 0 {
		return out
	}

	own := func(tag TagView) bool { return len(steps) == 1 || times[tag] < len(steps) }
	out.Common = slices.DeleteFunc(slices.Clone(steps[0].Tags), own)
	for _, step := range steps {
		step.Tags = slices.DeleteFunc(slices.Clone(step.Tags), func(tag TagView) bool { return !own(tag) })
		if len(step.Tags) > 0 {
			out.Apart = append(out.Apart, step)
		}
	}
	return out
}
