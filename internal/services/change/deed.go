package change

import (
	"path"
	"slices"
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
	DeedText   Deed = "text"   // a text of a book is saved anew
	DeedMove   Deed = "move"   // a book goes to another folder
	DeedUndo   Deed = "undo"   // it takes back one that is no longer known
	DeedCover  Deed = "cover"  // pictures of an album are replaced
	DeedArtist Deed = "artist" // or the picture of an artist
	DeedRemove Deed = "remove" // an album that is there twice goes to the trash

	DeedCoverNew  Deed = "cover.new"  // pictures where none gives way
	DeedArtistNew Deed = "artist.new" // or that of an artist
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
		if c.Library == model.MusicLibrary {
			return DeedLyrics // the only texts of the music
		}
		return DeedText
	case model.ChangeMove:
		return DeedMove
	case model.ChangePicture:
		return pictured(c)
	case model.ChangeRemove:
		return DeedRemove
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

// edited tells the words from all other tags.
func edited(c model.Change) Deed {
	words, others := false, false
	for _, step := range c.Steps {
		for name := range step.After {
			words, others = words || name == model.TagLyrics, others || name != model.TagLyrics
		}
	}
	if words && !others {
		return DeedLyrics
	}
	return DeedTags
}

// pictured tells the picture of an artist from those of an album.
func pictured(c model.Change) Deed {
	artist := func(step model.Step) bool {
		return step.To.Root == model.RootArtists || step.From.Root == model.RootArtists ||
			model.IsArtistPicture(step.To.Rel) || model.IsArtistPicture(step.From.Rel)
	}
	// What is replaced goes to the trash first, see plan.Swap.
	aside := func(step model.Step) bool { return step.Kind == model.StepMove && step.To.Root == model.RootTrash }
	added := !slices.ContainsFunc(c.Steps, aside)

	switch of := slices.ContainsFunc(c.Steps, artist); {
	case of && added:
		return DeedArtistNew
	case of:
		return DeedArtist
	case added:
		return DeedCoverNew
	}
	return DeedCover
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
	// Its Folder says where the entry lay, not what it is called.
	if c.Retires() {
		return c.Title, ""
	}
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

// Reversal is what taking a change back does, step by step. Of one that got
// stuck it is the most that can: see Reached.
func Reversal(c model.Change) []StepView {
	c.Steps = Reached(c)
	return View(plan.Reverse(c))
}

// Reached is the steps of a change that can have run. The log notes each step
// once it is done, in order, so one that got stuck may also have done the first
// without a note, but none after it. What of them is back already only the disk
// knows.
//
//	done, done, ?, –, – ─► the first three
//
// The log of a restored copy ended earlier than the change: any may have run.
func Reached(c model.Change) []model.Step {
	if c.State != model.StateStuck || c.Note == model.NoteRestored {
		return c.Steps
	}
	for i, step := range c.Steps {
		if step.ToSum == "" {
			return c.Steps[:i+1]
		}
	}
	return c.Steps
}
