package change

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// TrashDir is where the trash of this library lies.
func (s *Service) TrashDir() string { return s.folders[model.RootTrash] }

// Trash returns the files in the trash of this library with their sizes, by
// their names below it. A trash that is not there holds none. Left out are
// Kontor's own files and what is hidden at the top, as the lock. It only reads.
func (s *Service) Trash(ctx context.Context) (map[string]int64, error) {
	top := s.TrashDir()
	out := map[string]int64{}
	err := filepath.WalkDir(top, func(at string, entry fs.DirEntry, err error) error {
		// Emptied by hand meanwhile.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		rel, err := filepath.Rel(top, at)
		if err != nil || rel == "." {
			return err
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
			return err
		}
		out[filepath.ToSlash(rel)] = info.Size()
		return nil
	})
	return out, err
}
