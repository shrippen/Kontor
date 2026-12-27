package files

import (
	"errors"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"

	"kontor/internal/model"
)

// Room is what a disk has left. Two roots with one Disk share it.
type Room struct {
	Disk   uint64
	Free   int64 // bytes
	Memory bool  // the disk lies in memory: gone with a restart
}

// Room is that of the disk a root lies on. One not there yet, as RootWork may be, will
// lie on the disk of the folder above it.
func (f Folders) Room(root model.Root) (Room, error) {
	dir := f[root]
	if dir == "" {
		return Room{}, ErrOutside
	}
	for {
		var disk unix.Statfs_t
		err := unix.Statfs(dir, &disk)
		if errors.Is(err, fs.ErrNotExist) && dir != filepath.Dir(dir) {
			dir = filepath.Dir(dir)
			continue
		}
		if err != nil {
			return Room{}, err
		}
		var at unix.Stat_t
		err = unix.Stat(dir, &at)
		memory := int64(disk.Type) == unix.TMPFS_MAGIC || int64(disk.Type) == unix.RAMFS_MAGIC
		return Room{Disk: at.Dev, Free: int64(disk.Bavail) * int64(disk.Bsize), Memory: memory}, err
	}
}
