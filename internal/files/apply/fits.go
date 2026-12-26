package apply

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"kontor/internal/files/audio"
	"kontor/internal/model"
)

// UnfitError means writing tags into a file would be refused.
type UnfitError struct {
	File string
	Tag  string // the tag that would be damaged; "" when it is the format
	why  error
}

func (e *UnfitError) Error() string {
	return fmt.Sprintf("%s: %v", e.File, e.why)
}

// Fits tells without touching a file whether it can get these tags, or
// returns an UnfitError. Of an MP4 file it lets TagLib try on two copies
// without sound, among the temporary files of the system. For other formats
// it knows only whether Do can write them at all.
func (w *Writer) Fits(place model.Place, tags model.Tags) error {
	return w.fits(place, tags, model.ImagesKeep)
}

// FitsBare is Fits for a copy that also loses its pictures.
func (w *Writer) FitsBare(place model.Place, tags model.Tags) error {
	return w.fits(place, tags, model.ImagesDrop)
}

func (w *Writer) fits(place model.Place, tags model.Tags, images model.ImageAction) error {
	path, err := w.folders.Abs(place)
	if err != nil {
		return err
	}
	if !audio.Known(path) {
		return &UnfitError{File: filepath.Base(path), why: audio.ErrFormat}
	}

	if !audio.HasItems(path) {
		return nil
	}

	dir, err := os.MkdirTemp("", "kontor-fits-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	before, after := filepath.Join(dir, "before"+filepath.Ext(path)), filepath.Join(dir, "after"+filepath.Ext(path))
	for _, copied := range []string{before, after} {
		if err := audio.Hollow(path, copied); err != nil {
			return err
		}
	}

	dropped, err := retag(before, after, tags, w.twins)
	if err == nil && images == model.ImagesDrop {
		err = strip(before, after, tags, dropped)
	}
	var bad *tagError
	if errors.As(err, &bad) {
		return &UnfitError{File: filepath.Base(path), Tag: bad.tag, why: bad}
	}
	return err
}
