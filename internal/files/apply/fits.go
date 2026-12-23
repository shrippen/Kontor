package apply

import (
	"fmt"
	"path/filepath"

	"kontor/internal/files/audio"
	"kontor/internal/model"
)

// UnfitError means writing tags into a file would be refused.
type UnfitError struct {
	File string
	Tag  string // the tag that would be damaged; "" when it is the format
}

func (e *UnfitError) Error() string {
	if e.Tag == "" {
		return fmt.Sprintf("%s: %v", e.File, audio.ErrFormat)
	}
	return fmt.Sprintf("%s: %v: %q", e.File, ErrOdd, e.Tag)
}

// Fits tells without writing whether a file can get these tags, or returns
// an UnfitError. It does not foresee everything: Do checks what it wrote.
func (w *Writer) Fits(place model.Place, tags model.Tags) error {
	path, err := w.folders.Abs(place)
	if err != nil {
		return err
	}
	if !audio.Known(path) {
		return &UnfitError{File: filepath.Base(path)}
	}

	odd, err := audio.WillOdd(path, tags)
	if err != nil {
		return err
	}
	if odd != "" {
		return &UnfitError{File: filepath.Base(path), Tag: odd}
	}
	return nil
}
