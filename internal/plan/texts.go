package plan

import (
	"fmt"
	"path"
	"time"

	"kontor/internal/model"
)

// TextFile is a text of the library to be written. Sum is the hash of the file
// there now, "" if there is none.
type TextFile struct {
	Path, Sum, Content string
}

// Gone is a file of the library that goes to the trash.
type Gone struct{ Path, Sum string }

// Texts writes text files of one folder, such as lyrics, and then moves others
// to the trash, as a .txt that became a .lrc: never before it is written. A
// file that is replaced goes to the trash first, so undo brings the very file
// back:
//
//	library/A/1.lrc ─► trash/…-edited/A/1.lrc, text ─► library/A/1.lrc
//	text ─► library/A/2.lrc, then library/A/2.txt ─► trash/…-edited/A/2.txt
func Texts(title, folder string, write []TextFile, away []Gone, now time.Time) (model.Change, error) {
	change := model.Change{Kind: model.ChangeText, Title: title, Folder: folder, State: model.StatePlanned}
	trash := now.UTC().Format(editedStamp)
	taken := map[string]bool{}

	move := func(file, sum string) (model.Step, error) {
		if path.Dir(file) != folder || taken[file] {
			return model.Step{}, fmt.Errorf("%w: %q twice or not in %q", ErrPlan, file, folder)
		}
		taken[file] = true
		to := model.Place{Root: model.RootTrash, Rel: path.Join(trash, file)}
		return model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: file}, To: to, FromSum: sum}, nil
	}

	for _, file := range write {
		sum := model.ContentSum(file.Content)
		if sum == file.Sum {
			continue // it says that already
		}
		if path.Dir(file.Path) != folder {
			return model.Change{}, fmt.Errorf("%w: %q is not in %q", ErrPlan, file.Path, folder)
		}
		if file.Sum != "" {
			step, err := move(file.Path, file.Sum)
			if err != nil {
				return model.Change{}, err
			}
			change.Steps = append(change.Steps, step)
		}
		place := model.Place{Root: model.RootLibrary, Rel: file.Path}
		change.Steps = append(change.Steps, model.Step{Kind: model.StepWrite, From: place, To: place, FromSum: sum, Content: file.Content})
	}

	for _, file := range away {
		step, err := move(file.Path, file.Sum)
		if err != nil {
			return model.Change{}, err
		}
		change.Steps = append(change.Steps, step)
	}
	if len(change.Steps) == 0 {
		return model.Change{}, ErrSame
	}
	return change, nil
}
