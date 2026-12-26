package apply

import (
	"fmt"
	"os"
	"path"
	"strings"

	"kontor/internal/model"
)

// keepsArtists refuses any step in the folder of artist pictures but a picture
// written there, or moved to the trash and back, directly in the folder. The
// folder is never made: missing, it may be a disk that is not mounted.
func (w *Writer) keepsArtists(step model.Step) error {
	from, to := step.From.Root, step.To.Root
	if from != model.RootArtists && to != model.RootArtists {
		return nil
	}

	moved := step.Kind == model.StepMove && (from == model.RootTrash || to == model.RootTrash)
	written := step.Kind == model.StepWrite && from == to
	named := step.To
	if to != model.RootArtists {
		named = step.From
	}
	picture := model.PictureExts[strings.ToLower(path.Ext(named.Rel))] && !strings.Contains(named.Rel, "/")
	if !picture || !moved && !written {
		return fmt.Errorf("%w: %s %s to %s", errArtists, step.Kind, step.From, step.To)
	}

	info, err := os.Stat(w.folders[model.RootArtists])
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: %s (%s)", ErrFolder, w.folders[model.RootArtists], model.RootArtists)
	}
	return nil
}
