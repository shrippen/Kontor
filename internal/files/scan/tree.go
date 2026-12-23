package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// errOdd is a link, a pipe or the like: it cannot be read like a file, or not
// be moved like one.
var errOdd = errors.New("a link, or neither a file nor a folder")

// Level names what lies directly in a folder, without opening it. Hidden
// folders and half written files are left out; odd are links and the like.
func Level(folders files.Folders, place model.Place) (dirs []string, list []model.File, odd []string, err error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, plain(".", err)
	}
	for _, entry := range entries {
		switch {
		case isTemp(entry), entry.IsDir() && strings.HasPrefix(entry.Name(), "."):
		case entry.IsDir():
			dirs = append(dirs, entry.Name())
		case !entry.Type().IsRegular():
			odd = append(odd, entry.Name())
		default:
			file, err := describe(entry.Name(), entry)
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone since
			}
			if err != nil {
				return nil, nil, nil, plain(entry.Name(), err)
			}
			list = append(list, file)
		}
	}
	return dirs, list, odd, nil
}

// Tree names every file below a folder as Names does. hidden are those in
// hidden folders. With an error, which names what cannot be read or moved, both
// are not complete.
func Tree(ctx context.Context, folders files.Folders, place model.Place) (list []model.File, hidden []string, err error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, nil, err
	}
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, abs) // abs is below dir
		rel = filepath.ToSlash(rel)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			return plain(rel, err)
		case entry.IsDir(), isTemp(entry):
			return nil
		case !entry.Type().IsRegular():
			return plain(rel, errOdd)
		case strings.HasPrefix(rel, ".") && path.Dir(rel) != ".", strings.Contains(path.Dir(rel), "/."):
			hidden = append(hidden, rel)
			return nil
		}
		file, err := describe(rel, entry)
		if err != nil {
			return plain(rel, err)
		}
		list = append(list, file)
		return nil
	})
	return list, hidden, err
}

// plain says what is wrong with a file by its name in the folder, not by the
// whole path: `"CD2/x": permission denied`.
func plain(rel string, err error) error {
	var at *fs.PathError
	if errors.As(err, &at) {
		err = at.Err
	}
	return fmt.Errorf("%q: %w", rel, err)
}
