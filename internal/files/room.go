package files

import (
	"errors"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"

	"kontor/internal/model"
)

// Free is how many bytes can still be written to the disk of a root. One not there
// yet, as RootWork may be, will lie on the disk of the folder above it.
func (f Folders) Free(root model.Root) (int64, error) {
	dir := f[root]
	if dir == "" {
		return 0, ErrOutside
	}
	for {
		var disk unix.Statfs_t
		err := unix.Statfs(dir, &disk)
		if errors.Is(err, fs.ErrNotExist) && dir != filepath.Dir(dir) {
			dir = filepath.Dir(dir)
			continue
		}
		return int64(disk.Bavail) * int64(disk.Bsize), err
	}
}
