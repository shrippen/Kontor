package scan

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"go.senan.xyz/taglib"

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
		if skip == 0 {
			return model.Sniff(head[:n]), nil
		}
		from += skip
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
	if !format.Renamable() {
		return format, nil
	}
	worse, err := readsWorse(abs, format)
	if err != nil {
		return model.FormatUnknown, err
	}
	if worse {
		return format.Hide(), nil
	}
	return format, nil
}

// readsWorse says whether TagLib finds less under the ending of the format than
// under the name the file has: a field or picture is gone, or it cannot read the sound.
// Tags in front of the sound or behind it, which only the reader of the old
// name knows, do that.
func readsWorse(abs string, format model.FileFormat) (bool, error) {
	link, done, err := linked(abs, format)
	if err != nil {
		return false, err
	}
	defer done()

	now, err := taglib.ReadProperties(link)
	if err != nil || now.SampleRate == 0 {
		return true, nil
	}
	tags, err := taglib.ReadTags(link)
	if err != nil {
		return true, nil
	}
	// What cannot be read by the old name cannot be lost.
	old, err := taglib.ReadProperties(abs)
	if err == nil && (old.Length > 0 && now.Length == 0 || len(old.Images) > len(now.Images)) {
		return true, nil
	}
	before, err := taglib.ReadTags(abs)
	if err != nil {
		return false, nil
	}
	for field := range before {
		if _, ok := tags[field]; !ok {
			return true, nil
		}
	}
	return false, nil
}

// linked is a link to abs with the ending of the format, among the temporary
// files. done removes it.
func linked(abs string, format model.FileFormat) (path string, done func(), err error) {
	target, err := filepath.Abs(abs)
	if err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp("", "kontor-named-")
	if err != nil {
		return "", nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }

	// A short name: that of the file may have no room for a longer ending.
	path = filepath.Join(dir, "x"+format.Ext())
	if err := os.Symlink(target, path); err != nil {
		done()
		return "", nil, err
	}
	return path, done, nil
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
		if !model.IsAudio(name) {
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
// right ending. done removes the link. A hidden format is taken by its name,
// under which more is found.
//
//	inbox/a/01.mp3 (FLAC) ◄─ /tmp/kontor-named-x/x.flac
func Named(abs string) (path string, done func(), err error) {
	none := func() {}
	format, err := misnamed(abs)
	if err != nil || format == model.FormatUnknown || format.Hidden() {
		return abs, none, err
	}
	path, done, err = linked(abs, format)
	if err != nil {
		return abs, none, err
	}
	return path, done, nil
}
