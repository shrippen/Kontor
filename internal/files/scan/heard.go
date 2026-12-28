package scan

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"go.senan.xyz/natcmp"

	"kontor/internal/files"
	"kontor/internal/model"
)

// Heard reads what playing a track needs to know of it: codec, length, title.
// It gives up rather than wait for a drive that hangs.
func Heard(folders files.Folders, place model.Place) (model.Track, error) {
	return files.Timely(func() (model.Track, error) {
		abs, err := folders.Abs(place)
		if err != nil {
			return model.Track{}, err
		}
		return readTrack(abs)
	}, nil)
}

// audible tells whether a name below a folder may be heard: music that is no
// leftover ("._01.flac", ".kontor-x.flac") nor in a hidden folder, and no link
// that leaves the folder. "...One.flac" is music.
func audible(folders files.Folders, folder model.Place, name string) bool {
	if !model.IsAudio(name) || !filepath.IsLocal(name) {
		return false
	}
	parent, file := filepath.Split(name)
	if strings.Contains("/"+parent, "/.") || model.AppleDouble(file) || strings.HasPrefix(file, model.OwnPrefix) {
		return false
	}
	dir, err := folders.Abs(folder)
	if err != nil {
		return false
	}
	_, err = files.Folders{folder.Root: dir}.Abs(model.Place{Root: folder.Root, Rel: name})
	return err == nil
}

// Audible is audible, without waiting for a drive that hangs.
func Audible(folders files.Folders, folder model.Place, name string) (bool, error) {
	return files.Timely(func() (bool, error) { return audible(folders, folder, name), nil }, nil)
}

// HeardNames lists what of a folder may be heard, in the order it is heard.
func HeardNames(folders files.Folders, place model.Place) ([]string, error) {
	return files.Timely(func() ([]string, error) {
		names, err := Names(folders, place)
		names = slices.DeleteFunc(names, func(name string) bool { return !audible(folders, place, name) })
		slices.SortFunc(names, func(a, b string) int { return cmp.Or(natcmp.Compare(a, b), cmp.Compare(a, b)) })
		return names, err
	}, nil)
}
