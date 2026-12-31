package scan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// ErrOdd is files.ErrOdd.
var ErrOdd = files.ErrOdd

// errGone is no fs.ErrNotExist, which says that the folder asked for is not there.
var errGone = errors.New("it went while Kontor looked")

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
			file, err := describe(libraryOf(dir, place), entry.Name(), filepath.Join(dir, entry.Name()), entry)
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
// hidden folders. err names the first that cannot be read or moved; both lists
// have the rest.
func Tree(ctx context.Context, folders files.Folders, place model.Place) (list []model.File, hidden []string, err error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, nil, err
	}
	var first error
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, abs) // abs is below dir
		rel = filepath.ToSlash(rel)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			first = cmp.Or(first, plain(rel, err))
			return nil
		case entry.IsDir(), isTemp(entry):
			return nil
		case !entry.Type().IsRegular():
			first = cmp.Or(first, plain(rel, ErrOdd))
			return nil
		case strings.HasPrefix(rel, ".") && path.Dir(rel) != ".", strings.Contains(path.Dir(rel), "/."):
			hidden = append(hidden, rel)
			return nil
		}
		file, err := describe(libraryOf(dir, place), rel, abs, entry)
		if err != nil {
			first = cmp.Or(first, plain(rel, err))
			return nil
		}
		list = append(list, file)
		return nil
	})
	return list, hidden, cmp.Or(err, first)
}

// Every names every file below a folder as Names does, also what Kontor left
// half written. A link or the like is an error, as in Tree, and so is what goes
// meanwhile; fs.ErrNotExist is said of the folder itself alone.
func Every(folders files.Folders, place model.Place) ([]string, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	return every(dir, filepath.WalkDir)
}

func every(dir string, walk walker) ([]string, error) {
	var out []string
	err := walk(dir, func(abs string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, abs) // abs is below dir
		switch {
		case errors.Is(err, fs.ErrNotExist) && abs != dir:
			return plain(rel, errGone)
		case err != nil:
			return plain(rel, err)
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			return plain(rel, ErrOdd)
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}

// Bare names the folders below a folder that hold no file, each without those
// in it: "Scans" of x/{1.flac,Scans/Back/}.
func Bare(folders files.Folders, place model.Place) ([]string, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	var found []string // parents first
	full := map[string]bool{}
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, abs) // abs is below dir
		rel = filepath.ToSlash(rel)
		switch {
		case err != nil:
			return plain(rel, err)
		case rel == ".":
		case entry.IsDir():
			found = append(found, rel)
		default:
			for up := path.Dir(rel); up != "."; up = path.Dir(up) {
				full[up] = true
			}
		}
		return nil
	})
	out := slices.DeleteFunc(found, func(folder string) bool {
		up := path.Dir(folder)
		return full[folder] || up != "." && !full[up]
	})
	return out, err
}

// Outside names all that lies in a folder and below, by its path below the root,
// but not what is in a folder that skip names. names are files, links and the
// like, shut the folders that cannot be read. No file is looked at. What goes
// meanwhile is left out.
func Outside(ctx context.Context, folders files.Folders, place model.Place, skip func(folder string) bool) (names, shut []string, err error) {
	base, err := folders.Abs(model.Place{Root: place.Root, Rel: "."})
	if err != nil {
		return nil, nil, err
	}
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, nil, err
	}
	err = filepath.WalkDir(dir, func(abs string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(base, abs) // abs is below base
		rel = filepath.ToSlash(rel)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil && abs == dir:
			return plain(rel, err)
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			shut = append(shut, rel)
			return nil
		case entry.IsDir():
			if abs != dir && skip(rel) {
				return filepath.SkipDir
			}
			return enter(abs, rel, abs == dir, &shut)
		}
		names = append(names, rel)
		return nil
	})
	return names, shut, err
}

// Listed names the files and folders right in a folder, by their paths below the root.
// It looks at none of them, so it needs no right to enter the folder.
func Listed(folders files.Folders, place model.Place) (names, dirs []string, err error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(abs)
	for _, entry := range entries {
		name := path.Join(place.Rel, entry.Name())
		if entry.IsDir() {
			dirs = append(dirs, name)
		} else {
			names = append(names, name)
		}
	}
	return names, dirs, err
}

// enter leaves out a folder that may be listed but not entered: of what lies in it
// only the names are known. Of the folder asked for it is an error.
func enter(abs, rel string, asked bool, shut *[]string) error {
	_, err := os.Lstat(abs + "/.")
	if !errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if asked {
		return plain(rel, err)
	}
	*shut = append(*shut, rel)
	return filepath.SkipDir
}

// Obstacle names the first part of a path that is there and no folder, but a file
// or a link: nothing gets past it. "" if there is none. With an error it names the
// folder that does not let anybody look.
func Obstacle(folders files.Folders, place model.Place) (string, error) {
	at := "."
	for _, name := range strings.Split(place.Rel, "/") {
		next := path.Join(at, name)
		info, err := os.Lstat(filepath.Join(folders[place.Root], next))
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return at, plain(at, err)
		}
		if !info.IsDir() {
			return next, nil
		}
		at = next
	}
	return "", nil
}

// Within says whether a place is a folder or would lie in it, whatever their
// names say: the disk may not tell "Fog" from "fog", or a link leads there.
func Within(folders files.Folders, folder, place model.Place) (bool, error) {
	dir, err := folders.Abs(folder)
	if err != nil {
		return false, err
	}
	outer, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	at, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	for ; at != folders[place.Root]; at = filepath.Dir(at) {
		info, err := os.Stat(at)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if os.SameFile(outer, info) {
			return true, nil
		}
	}
	return false, nil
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
