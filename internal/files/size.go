package files

import (
	"context"
	"io/fs"
	"path/filepath"
)

// Size adds up the bytes of the files below dir; links are not followed, but
// for dir itself. It ends with the ctx.
func Size(ctx context.Context, dir string) (int64, error) {
	// WalkDir does not follow a link at its top.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return 0, err
	}

	var all int64
	err = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			if err == nil {
				err = ctx.Err()
			}
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		all += info.Size()
		return nil
	})
	return all, err
}
