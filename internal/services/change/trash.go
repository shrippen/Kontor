package change

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
)

// ErrNoTrash says that the folder of the trash is not there.
var ErrNoTrash = errors.New("the folder of the trash is missing")

// TrashDir is where the trash of this library lies.
func (s *Service) TrashDir() string { return s.folders[model.RootTrash] }

// TrashDisk is the device the trash lies on, or 0 if that cannot be told. A
// drive that is not mounted leaves its folder on another.
func (s *Service) TrashDisk() uint64 {
	room, err := s.folders.Room(model.RootTrash)
	if err != nil {
		return 0
	}
	return room.Disk
}

// Trash returns the files in the trash of this library with their sizes, by
// their names below it, and the folders below it there is no right to read. A
// trash that is not there is ErrNoTrash; if the library is away too, or the
// trash is empty and the library is, that is the error: then its disk is. Left
// out are Kontor's own files and what is hidden at the top, as the lock. It only
// reads.
func (s *Service) Trash(ctx context.Context) (map[string]int64, []string, error) {
	top := s.TrashDir()
	if _, err := os.Stat(top); errors.Is(err, fs.ErrNotExist) {
		if err := s.Present(); err != nil {
			return nil, nil, err
		}
		return nil, nil, ErrNoTrash
	}

	// WalkDir does not follow a link at its top.
	top, err := filepath.EvalSymlinks(top)
	if err != nil {
		return nil, nil, err
	}

	out, shut := map[string]int64{}, []string(nil)
	// leave skips a folder there is no right to read, or gives err back.
	leave := func(folder string, err error) error {
		if !errors.Is(err, fs.ErrPermission) || folder == "." {
			return err
		}
		if !slices.Contains(shut, folder) {
			shut = append(shut, folder)
		}
		return filepath.SkipDir
	}

	err = filepath.WalkDir(top, func(at string, entry fs.DirEntry, walking error) error {
		// Emptied by hand meanwhile.
		if errors.Is(walking, fs.ErrNotExist) {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		rel, err := filepath.Rel(top, at)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if walking != nil {
			return leave(rel, walking)
		}
		if rel == "." {
			return nil
		}
		own := strings.HasPrefix(entry.Name(), model.OwnPrefix) || rel == entry.Name() && strings.HasPrefix(rel, ".")
		switch {
		case own && entry.IsDir():
			return filepath.SkipDir
		case own || entry.IsDir():
			return nil
		}

		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return leave(path.Dir(rel), err)
		}
		out[rel] = info.Size()
		return nil
	})
	if err == nil && len(out) == 0 {
		err = s.Present()
	}
	return out, shut, err
}
