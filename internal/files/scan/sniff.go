package scan

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"kontor/internal/files"
	"kontor/internal/model"
)

// mostID3 is how many ID3 tags in front of each other are read past.
const mostID3 = 4

// Format tells what a file is by its first bytes, behind the ID3 tags in front.
// ID3 before nothing known tells nothing.
func Format(abs string) (model.FileFormat, error) {
	f, err := files.Open(abs)
	if err != nil {
		return model.FormatUnknown, err
	}
	defer f.Close()

	head := make([]byte, model.SniffLen)
	var from int64
	for tags := 0; tags <= mostID3; tags++ {
		n, err := f.ReadAt(head, from)
		if err != nil && !errors.Is(err, io.EOF) {
			return model.FormatUnknown, err
		}
		skip := model.ID3Size(head[:n])
		if skip > 0 {
			from += skip
			continue
		}
		if tags > 0 {
			return model.Sniff(head[:n]).BehindID3(), nil
		}
		return model.Sniff(head[:n]), nil
	}
	return model.FormatUnknown, nil
}

// Misnamed returns the format of a file whose extension says another, else
// FormatUnknown.
func Misnamed(folders files.Folders, place model.Place) (model.FileFormat, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.FormatUnknown, err
	}
	return misnamed(abs)
}

func misnamed(abs string) (model.FileFormat, error) {
	format, err := Format(abs)
	if err != nil || format.Fits(abs) {
		return model.FormatUnknown, err
	}
	return format, nil
}

// MisnamedIn lists the misnamed audio files below a folder, by name. A file
// that cannot be read is left out: reading it says why.
func MisnamedIn(folders files.Folders, place model.Place) ([]model.Misnamed, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	names, err := Names(folders, place)
	if err != nil {
		return nil, err
	}

	out := []model.Misnamed{} // none, which is not the same as not looked at
	for _, name := range names {
		if !isAudio(name) {
			continue
		}
		format, err := misnamed(filepath.Join(dir, filepath.FromSlash(name)))
		if err == nil && format != model.FormatUnknown {
			out = append(out, model.Misnamed{File: name, Format: format})
		}
	}
	return out, nil
}

// Named gives the path under which TagLib and the like, which go by the name,
// take a file for what it is: abs itself, or for a misnamed one a link with the
// right ending among the temporary files. done removes the link. A format an
// ID3 tag hides is taken by its name, as that is all TagLib can.
//
//	inbox/a/01.mp3 (FLAC) ◄─ /tmp/kontor-named-x/01.flac
func Named(abs string) (path string, done func(), err error) {
	none := func() {}
	format, err := misnamed(abs)
	if err != nil || format == model.FormatUnknown || format.Hidden() {
		return abs, none, err
	}

	dir, err := os.MkdirTemp("", "kontor-named-")
	if err != nil {
		return abs, none, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	target, err := filepath.Abs(abs)
	if err == nil {
		// A short name: that of the file may have no room for a longer ending.
		path = filepath.Join(dir, "x"+format.Ext())
		err = os.Symlink(target, path)
	}
	if err != nil {
		done()
		return abs, none, err
	}
	return path, done, nil
}
