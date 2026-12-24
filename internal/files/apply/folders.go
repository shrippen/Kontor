package apply

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"kontor/internal/files"
	"kontor/internal/model"
)

// folderBits are the rights of a folder that a new one takes over.
const folderBits = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

// foldersFor makes the folders a moved file goes to. Those of a book that gets
// another place are like the ones they stand for, and new ones above it like the
// one they are made in: other programs may write in them by their group.
//
//	Ann/[Fog]/CD1/1.mp3 ─► Bob/Rain/Fog/CD1/1.mp3   CD1 like CD1, Fog like [Fog], Rain like Bob
func (w *Writer) foldersFor(step model.Step, from, to string) error {
	if step.Depth == 0 {
		return os.MkdirAll(filepath.Dir(to), dirMode)
	}
	return makeLike(filepath.Dir(from), filepath.Dir(to), step.Depth)
}

// makeLike makes a folder and those above it that are missing: the lowest depth
// ones like those of the other path, the rest like the one above.
func makeLike(like, dir string, depth int) error {
	if there, err := files.Exists(dir); err != nil || there {
		return err
	}
	above := filepath.Dir(dir)
	if err := makeLike(filepath.Dir(like), above, depth-1); err != nil {
		return err
	}
	if err := os.Mkdir(dir, dirMode); err != nil {
		return err
	}
	if depth <= 0 {
		like = above
	}
	if err := takeOver(like, dir); err != nil {
		slog.Warn("a new folder has not all rights it should", "folder", dir, "like", like, "err", err)
	}
	return nil
}

// takeOver gives a new folder owner, group and rights of another, as far as the
// disk lets Kontor. Kontor itself can always write in it.
func takeOver(like, dir string) error {
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	var owner error
	if at, ok := info.Sys().(*syscall.Stat_t); ok {
		// Only root gives a folder away; the group may work without.
		if os.Lchown(dir, int(at.Uid), int(at.Gid)) != nil {
			owner = os.Lchown(dir, -1, int(at.Gid))
		}
	}
	return errors.Join(owner, os.Chmod(dir, info.Mode()&folderBits|0o700)) // after the owner: that may clear the bits
}
