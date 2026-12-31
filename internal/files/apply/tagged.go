package apply

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.senan.xyz/taglib"

	"kontor/internal/files/audio"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// A copy with new tags or without pictures is made beside its place and read
// back before it takes it.

func copyTagged(from, to string, tags model.Tags, images model.ImageAction, others twins) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	half := temp(to)
	if err := prepare(from, half, tags, images, others); err != nil {
		return err
	}
	return rename(half, to)
}

// prepare writes a complete, checked copy with the new tags and, if asked,
// without pictures. TagLib writes into the file itself, so it must never
// get the original.
func prepare(from, half string, tags model.Tags, images model.ImageAction, others twins) error {
	if err := copyFile(from, half); err != nil {
		return err
	}
	if len(tags) == 0 && images != model.ImagesDrop {
		return nil
	}

	// TagLib writes the format of the name: into another it must not.
	format, err := scan.Format(half)
	if err != nil {
		return err
	}
	if !format.Fits(half) {
		return fmt.Errorf("%w: %s", ErrEnding, strings.TrimPrefix(filepath.Base(half), model.OwnPrefix))
	}
	// Reading goes by the name too, and from may have a wrong one.
	named, done, err := scan.Named(from)
	if err != nil {
		return err
	}
	defer done()
	from = named

	dropped, err := retag(from, half, tags, others)
	if err != nil {
		return err
	}
	if images == model.ImagesDrop {
		if err := strip(from, half, tags, dropped); err != nil {
			return err
		}
	}
	if err := syncFile(half); err != nil {
		return err
	}

	// TagLib says nothing when the disk is full.
	was, err := audio.Sum(from)
	if err != nil {
		return err
	}
	now, err := audio.Sum(half)
	if err != nil {
		return fmt.Errorf("%w: %w", audio.ErrSound, err)
	}
	if now != was {
		return audio.ErrSound
	}
	return nil
}

// tagError is what went wrong with which tag.
type tagError struct {
	why error
	tag string
}

func (e *tagError) Error() string { return fmt.Sprintf("%v: %q", e.why, e.tag) }
func (e *tagError) Unwrap() error { return e.why }

// retag writes the tags into the copy and reads them back; dropped names the
// items it took out on purpose.
func retag(from, half string, tags model.Tags, others twins) (dropped []string, err error) {
	if len(tags) == 0 {
		return nil, nil
	}

	if others == dropTwins {
		if dropped, err = audio.DropTwins(half, tags); err != nil {
			return nil, err
		}
	}
	if err := taglib.WriteTags(half, tags, 0); err != nil {
		return nil, err
	}
	odd, err := audio.OddItem(from, half, tags, dropped)
	if err != nil {
		return nil, err
	}
	if odd != "" {
		return nil, &tagError{ErrOdd, odd}
	}
	differs, err := differing(half, tags)
	if err != nil {
		return nil, err
	}
	if differs != "" {
		return nil, &tagError{ErrVerify, differs}
	}
	lost, err := audio.LostRole(from, half, tags)
	if err != nil {
		return nil, err
	}
	if lost != "" {
		return nil, &tagError{ErrPeople, lost}
	}
	return dropped, nil
}

// strip takes the pictures out of the copy. TagLib writes all of the tags for
// that, and of an M4A file it loses some: a name with a colon or in Latin-1.
func strip(from, half string, tags model.Tags, dropped []string) error {
	if err := dropImages(half); err != nil {
		return err
	}
	odd, err := audio.OddItem(from, half, tags, append(dropped, audio.PictureItem))
	if err != nil {
		return err
	}
	if odd != "" {
		return &tagError{ErrOdd, odd}
	}
	return nil
}

// imageCount is the number of pictures embedded in a file.
func imageCount(path string) (int, error) {
	props, err := taglib.ReadProperties(path)
	return len(props.Images), err
}

// dropImages removes every embedded picture: TagLib clears one index per
// call, so it clears the first until none is left.
func dropImages(path string) error {
	for range maxImages {
		count, err := imageCount(path)
		if err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if err := taglib.WriteImage(path, nil); err != nil {
			return err
		}
	}

	// The last call may have removed the last one.
	count, err := imageCount(path)
	if err != nil {
		return err
	}
	if count != 0 {
		return errImages
	}
	return nil
}
