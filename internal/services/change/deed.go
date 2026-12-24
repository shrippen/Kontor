package change

import (
	"path"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Deed is what a change does, as the owner would say it; the texts of the
// pages are deed.<deed>.
type Deed string

const (
	DeedStore  Deed = "store"  // an album or book comes into the library
	DeedJoin   Deed = "join"   // tracks join an album that is there
	DeedLane   Deed = "lane"   // an inbox folder goes to another lane
	DeedTrash  Deed = "trash"  // or to the trash
	DeedSplit  Deed = "split"  // or becomes several
	DeedTags   Deed = "tags"   // tags of an album change
	DeedLyrics Deed = "lyrics" // of them the words alone
	DeedCover  Deed = "cover"  // only its cover
	DeedText   Deed = "text"   // a text of a book is saved anew
	DeedMove   Deed = "move"   // a book goes to another folder
	DeedUndo   Deed = "undo"   // it takes back one that is no longer known
)

// DeedOf says what a change does. For an undo ask about the change it undoes.
func DeedOf(c model.Change) Deed {
	switch c.Kind {
	case model.ChangeImport:
		if len(c.Joins) > 0 {
			return DeedJoin
		}
		return DeedStore
	case model.ChangeShelve:
		return shelved(c)
	case model.ChangeEdit:
		return edited(c)
	case model.ChangeText:
		return DeedText
	case model.ChangeMove:
		return DeedMove
	}
	return DeedUndo
}

func shelved(c model.Change) Deed {
	targets := targetsOf(c)
	switch {
	case len(targets) > 1:
		return DeedSplit
	case len(c.Steps) > 0 && c.Steps[0].To.Root == model.RootTrash:
		return DeedTrash
	}
	return DeedLane
}

// targetsOf are the folders the files of a shelve go to, in order:
//
//	auto/Mix/1.flac ─► auto/Mix - Fog/1.flac, auto/Mix/2.flac ─► auto/Mix - Sea/2.flac
func targetsOf(c model.Change) (out []string) {
	seen := map[string]bool{}
	for _, step := range c.Steps {
		to := strings.TrimSuffix(step.To.Rel, strings.TrimPrefix(step.From.Rel, c.Folder))
		if !seen[to] {
			seen[to] = true
			out = append(out, to)
		}
	}
	return out
}

// edited tells the words and the cover from all other tags.
func edited(c model.Change) Deed {
	words, others, covers := false, false, false
	for _, step := range c.Steps {
		for name := range step.After {
			words, others = words || name == model.TagLyrics, others || name != model.TagLyrics
		}
		covers = covers || step.Kind == model.StepWrite && model.IsCover(step.To.Rel)
	}
	switch {
	case others:
		return DeedTags
	case words:
		return DeedLyrics
	case covers:
		return DeedCover
	}
	return DeedTags
}

// Lane is the lane a change puts an inbox folder in, "" for all else.
func Lane(c model.Change) string {
	if DeedOf(c) != DeedLane || len(c.Steps) == 0 {
		return ""
	}
	lane, _, _ := strings.Cut(c.Steps[0].To.Rel, "/")
	return lane
}

// NameOf is what the change itself calls its album or book, and by whom that
// is; "" for what it does not say.
func NameOf(c model.Change) (name, by string) {
	tags := Wanted(c)
	name, by = strings.Join(tags[model.TagAlbum], "; "), strings.Join(tags[model.TagAlbumArtist], "; ")
	if c.Kind == model.ChangeShelve || c.Kind == model.ChangeUndo && name == "" && c.Title == c.Folder {
		return path.Base(c.Folder), ""
	}
	if name == "" && c.Library != model.MusicLibrary {
		name = c.Title
	}
	return name, by
}

// Reversal is what taking a change back does, step by step. One that got stuck
// may have done only some of it: then only that goes back.
func Reversal(c model.Change) []StepView { return View(plan.Reverse(c)) }
