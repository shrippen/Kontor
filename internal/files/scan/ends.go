package scan

import (
	"context"
	"errors"
	"fmt"

	"kontor/internal/files"
	"kontor/internal/model"
)

// fadedBelow is the level in dBFS under which an end has faded out.
const fadedBelow = -50.0

// Ears tells how loud the last moment of a file is, in dBFS.
type Ears interface {
	EndLevel(ctx context.Context, file string) (float64, error)
}

// ErrUnheard means the end of a file could not be listened to; the error
// behind it says why.
var ErrUnheard = errors.New("the end cannot be heard")

// CheckByEar is Check that listens where the format cannot tell: an MP3 that
// ends inside a frame without saying its length may lack a moment or much. If
// the sound had faded out, it lacks at most the moment and is Frayed; if it is
// loud or nobody can tell (ears is nil or fails), it stays Cut. A failure to
// listen comes beside Cut. The damage check of the music, the replacing of
// an album and the import of an audiobook use this one judgement, each deciding
// what follows.
func CheckByEar(ctx context.Context, folders files.Folders, place model.Place, ears Ears) (model.Damage, model.File, error) {
	what, file, err := Check(folders, place)
	if what != model.Cut || ears == nil {
		return what, file, err
	}
	what, err = byEar(ctx, folders, place, ears)
	return what, file, err
}

// byEar judges a file that is Cut.
func byEar(ctx context.Context, folders files.Folders, place model.Place, ears Ears) (model.Damage, error) {
	untold, err := isUntold(folders, place)
	if err != nil || !untold {
		return model.Cut, err
	}
	abs, err := folders.Abs(place)
	if err != nil {
		return model.Cut, err
	}

	level, err := ears.EndLevel(ctx, abs)
	if err != nil {
		return model.Cut, fmt.Errorf("%w: %w", ErrUnheard, err)
	}
	if level < fadedBelow {
		return model.Frayed, nil
	}
	return model.Cut, nil
}
