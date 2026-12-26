package plan

import (
	"fmt"
	"path"
	"time"

	"kontor/internal/model"
)

// picturesStamp names the folder of the trash replaced pictures and the tracks
// that lose theirs are put in.
const picturesStamp = trashStamp + ".000-pictures"

// Kept is a file as it lies now.
type Kept struct {
	Place model.Place
	Sum   string // hash of the file
}

// Picture is a picture to be written.
type Picture struct {
	Place   model.Place
	Content string // the bytes
}

// Pictures says which pictures of one folder give way to which.
type Pictures struct {
	Title, Folder string    // see model.Change
	Old           []Kept    // pictures that go to the trash
	New           []Picture // pictures written
	Strip         []Kept    // tracks that lose the pictures embedded in them (E-18)
}

// Swap puts pictures in place of others (C-01, C-02, C-04). Nothing is
// overwritten: the old go to the trash first; a track comes back as a copy
// without its pictures, so undo brings the very files back:
//
//	A/folder.jpg ─► trash/…-pictures/library/A/folder.jpg
//	                A/cover.jpg written
//	A/1.flac ─► trash/…/library/A/1.flac ─► A/1.flac (no picture)
func Swap(p Pictures, now time.Time) (model.Change, error) {
	old, put := unchanged(p.Old, p.New)
	if len(old)+len(put)+len(p.Strip) == 0 {
		return model.Change{}, ErrSame
	}

	change := model.Change{Kind: model.ChangePicture, Title: p.Title, Folder: p.Folder, State: model.StatePlanned}
	stamp := now.UTC().Format(picturesStamp)
	aside := func(one Kept) model.Place {
		kept := model.Place{Root: model.RootTrash, Rel: path.Join(stamp, string(one.Place.Root), one.Place.Rel)}
		change.Steps = append(change.Steps, model.Step{Kind: model.StepMove, From: one.Place, To: kept, FromSum: one.Sum})
		return kept
	}

	for _, one := range old {
		aside(one)
	}
	for _, one := range put {
		if one.Content == "" {
			return model.Change{}, fmt.Errorf("%w: an empty picture for %s", ErrPlan, one.Place)
		}
		change.Steps = append(change.Steps, model.Step{
			Kind: model.StepWrite, From: one.Place, To: one.Place, FromSum: model.ContentSum(one.Content), Content: one.Content,
		})
	}
	for _, track := range p.Strip {
		kept := aside(track)
		change.Steps = append(change.Steps, model.Step{Kind: model.StepCopy, From: kept, To: track.Place, FromSum: track.Sum, Images: model.ImagesDrop})
	}
	return change, nil
}

// unchanged leaves out what already lies where it is to be written, as it is.
func unchanged(old []Kept, put []Picture) (gone []Kept, written []Picture) {
	there := map[model.Place]string{}
	for _, one := range old {
		there[one.Place] = one.Sum
	}
	same := map[model.Place]bool{}
	for _, one := range put {
		if sum, ok := there[one.Place]; ok && sum == model.ContentSum(one.Content) {
			same[one.Place] = true
			continue
		}
		written = append(written, one)
	}
	for _, one := range old {
		if !same[one.Place] {
			gone = append(gone, one)
		}
	}
	return gone, written
}
