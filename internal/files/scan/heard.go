package scan

import (
	"cmp"
	"slices"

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

// HeardNames lists the audio files below a folder, in the order they are
// heard; a link that leaves the root is none.
func HeardNames(folders files.Folders, place model.Place) ([]string, error) {
	return files.Timely(func() ([]string, error) {
		names, err := Names(folders, place)
		names = slices.DeleteFunc(names, func(name string) bool {
			_, outside := folders.Abs(model.Place{Root: place.Root, Rel: place.Rel + "/" + name})
			return !isAudio(name) || outside != nil
		})
		slices.SortFunc(names, func(a, b string) int { return cmp.Or(natcmp.Compare(a, b), cmp.Compare(a, b)) })
		return names, err
	}, nil)
}
