package plan

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"kontor/internal/model"
)

// retiredStamp names the folder of the trash an original is put in.
const retiredStamp = "-backup"

// Retire puts an entry of backup, a folder or a loose file, in the trash:
// every file under the same name. held are the files below the folder,
// subfolders included, whatever they are; of a loose file one with the name "".
//
//	backup/Fog/{CD1/1.mp3,cover.jpg} ─► trash/<time>-backup/Fog/{CD1/1.mp3,cover.jpg}
//
// It is a shelve, as the libraries of audiobooks share backup as they do the
// inbox. Reverse brings all back.
func Retire(entry string, held []Held, now time.Time) (model.Change, error) {
	if !filepath.IsLocal(entry) || entry == "." || path.Base(entry) != entry || len(held) == 0 {
		return model.Change{}, fmt.Errorf("%w: no files or no entry of backup: %q", ErrPlan, entry)
	}

	from := model.Place{Root: model.RootBackup, Rel: entry}
	change := model.Change{Kind: model.ChangeShelve, Title: entry, Folder: from.String(), State: model.StatePlanned}
	to := path.Join(now.UTC().Format(trashStamp)+retiredStamp, entry)
	for _, file := range held {
		if file.Name == "" && len(held) > 1 || file.Name != "" && !filepath.IsLocal(file.Name) {
			return model.Change{}, fmt.Errorf("%w: %q is no file of %q", ErrPlan, file.Name, entry)
		}
		// Other steps take such a name for their own, and remove the file.
		if strings.HasPrefix(path.Base(path.Join(entry, file.Name)), model.OwnPrefix) {
			return model.Change{}, fmt.Errorf("%w: %q is a file Kontor left half written", ErrPlan, file.Name)
		}
		change.Steps = append(change.Steps, model.Step{
			Kind:    model.StepMove,
			From:    model.Place{Root: model.RootBackup, Rel: path.Join(entry, file.Name)},
			To:      model.Place{Root: model.RootTrash, Rel: path.Join(to, file.Name)},
			FromSum: file.Sum,
		})
	}
	return change, nil
}
