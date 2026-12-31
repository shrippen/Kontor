package scan

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// List names the files of every folder below a root that holds audio
// files, without opening them. Hidden folders are left out. bare names the
// files of the folders that hold files but no audio, each empty folder with
// an empty list, and as nil what is not known: each hidden folder, and each
// copy of Kontor's that is not finished, by its own path.
//
// A folder below the root without the right to look into it is left out with all in
// it, and is nil in bare; a ShutError names them beside what was found. Any other
// error may be of the whole disk or network, so nothing is returned.
func List(ctx context.Context, folders files.Folders, root model.Root) (albums, bare map[string][]model.File, err error) {
	return list(ctx, folders, root, filepath.WalkDir)
}

func list(ctx context.Context, folders files.Folders, root model.Root, walk walker) (albums, bare map[string][]model.File, err error) {
	base, err := folders.Abs(model.Place{Root: root, Rel: "."})
	if err != nil {
		return nil, nil, err
	}

	out := map[string][]model.File{}
	var hidden []string
	var shut model.Shut
	dirs, parents := []string{}, map[string]bool{}
	err = walk(base, func(abs string, entry fs.DirEntry, err error) error {
		if err := errors.Join(err, ctx.Err()); err != nil {
			return skipShut(base, lacking(base, abs, entry), err, &shut)
		}
		if entry.IsDir() {
			return listDir(base, abs, entry, &dirs, parents, &hidden)
		}
		folder, err := filepath.Rel(base, filepath.Dir(abs))
		if err != nil {
			return err
		}
		if isTemp(entry) {
			if folder != "." || entry.Name() != MarkName {
				hidden = append(hidden, abs)
			}
			return nil
		}
		file, err := describe(libraryOf(base, model.Place{Root: root, Rel: "."}), entry.Name(), abs, entry)
		if err != nil {
			return skipShut(base, filepath.Dir(abs), err, &shut)
		}
		out[folder] = append(out[folder], file)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	inShut := func(folder string) bool {
		return slices.ContainsFunc(shut, func(at string) bool { return folder == at || strings.HasPrefix(folder, at+"/") })
	}
	maps.DeleteFunc(out, func(folder string, _ []model.File) bool { return inShut(folder) })
	bare = map[string][]model.File{}
	// A folder with nothing in it: an empty list, not nil (unknown content).
	for _, folder := range dirs {
		if !parents[folder] && out[folder] == nil && !inShut(folder) {
			bare[folder] = []model.File{}
		}
	}
	for folder, list := range out {
		if !hasAudio(list) {
			bare[folder] = list
			delete(out, folder)
		}
	}
	for _, abs := range hidden {
		rel, err := filepath.Rel(base, abs)
		if err != nil {
			return nil, nil, err
		}
		bare[rel] = nil
	}
	if shut == nil {
		return out, bare, nil
	}
	for _, folder := range shut {
		bare[folder] = nil
	}
	return out, bare, &ShutError{Folders: shut}
}

// lacking is the folder the right lacks at if abs cannot be read: that above it, if
// that may be listed but not entered.
func lacking(base, abs string, entry fs.DirEntry) string {
	if abs == base || entry == nil {
		return abs
	}
	if _, err := entry.Info(); errors.Is(err, fs.ErrPermission) {
		return filepath.Dir(abs)
	}
	return abs
}

// skipShut leaves out a folder below base if err only says that there is no right to
// it. Some say so not of the folder but of each file in it.
func skipShut(base, dir string, err error, shut *model.Shut) error {
	if dir == base || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	rel, relErr := filepath.Rel(base, dir)
	if relErr != nil {
		return relErr
	}
	if !slices.Contains(*shut, rel) {
		// What lies in it was looked at first, if the right to its files alone lacks.
		*shut = append(slices.DeleteFunc(*shut, func(at string) bool { return strings.HasPrefix(at, rel+"/") }), rel)
	}
	return filepath.SkipDir
}

// listDir notes a folder for List: hidden ones are skipped and kept apart,
// the others are remembered with their parent, to find the empty ones.
func listDir(base, abs string, entry fs.DirEntry, dirs *[]string, parents map[string]bool, hidden *[]string) error {
	if abs == base {
		return nil
	}
	if strings.HasPrefix(entry.Name(), ".") {
		*hidden = append(*hidden, abs)
		return filepath.SkipDir
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil {
		return err
	}
	*dirs = append(*dirs, rel)
	parents[filepath.Dir(rel)] = true
	return nil
}

// ShutError names the folders List had no right to look into; all else it found.
type ShutError struct{ Folders model.Shut }

func (e *ShutError) Error() string {
	return "no right to look into " + strings.Join(e.Folders, ", ")
}

// Open parts what List returns as its error: the folders that are shut, which a
// caller can do without, and what keeps it from going on.
func Open(err error) (model.Shut, error) {
	if shut, ok := errors.AsType[*ShutError](err); ok {
		return shut.Folders, nil
	}
	return nil, err
}
