package plan

import (
	"fmt"
	"path"
	"time"

	"kontor/internal/model"
)

// Folder is a folder of the library with all files below it.
type Folder struct {
	Path string
	Held []Held
}

// Remove puts an album in the trash, the folders it lies in as a whole: every
// file below them, whatever it is, moved to the same name below a folder of
// the trash. Reverse brings them back.
//
//	Ann/Fog/CD1/1.flac ─► trash/<time>-doubled/Ann/Fog/CD1/1.flac
func Remove(title string, folders []Folder, now time.Time) (model.Change, error) {
	if len(folders) == 0 {
		return model.Change{}, fmt.Errorf("%w: no folder of %q", ErrPlan, title)
	}

	change := model.Change{Kind: model.ChangeRemove, Title: title, Folder: folders[0].Path, State: model.StatePlanned}
	to := now.UTC().Format(trashStamp) + model.DoubledMark
	for _, folder := range folders {
		if len(folder.Held) == 0 || folder.Path == "" || folder.Path == "." {
			return model.Change{}, fmt.Errorf("%w: no files in %q", ErrPlan, folder.Path)
		}
		for _, file := range folder.Held {
			change.Steps = append(change.Steps, model.Step{
				Kind:    model.StepMove,
				From:    model.Place{Root: model.RootLibrary, Rel: path.Join(folder.Path, file.Name)},
				To:      model.Place{Root: model.RootTrash, Rel: path.Join(to, folder.Path, file.Name)},
				FromSum: file.Sum,
			})
		}
	}
	return change, nil
}
