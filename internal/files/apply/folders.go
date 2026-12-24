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

// foldersFor makes the folders a moved file goes to. Within one root, as a
// book that gets another place in the library, each new one is like the one it
// stands for, counted from the file up: other programs may write in them by
// their group.
//
//	Ann/[Fog]/CD1/1.mp3 ─► Ann/Rain/1 - Fog/CD1/1.mp3   CD1 like CD1, "1 - Fog" like [Fog], Rain like Ann
func (w *Writer) foldersFor(step model.Step, from, to string) error {
	if step.From.Root != step.To.Root {
		return os.MkdirAll(filepath.Dir(to), dirMode)
	}
	return makeLike(filepath.Dir(from), filepath.Dir(to), w.folders[step.From.Root])
}

// makeLike makes a folder like another, with those above it that are missing.
func makeLike(like, dir, root string) error {
	if there, err := files.Exists(dir); err != nil || there {
		return err
	}
	above := root
	if like != root {
		above = filepath.Dir(like)
	}
	if err := makeLike(above, filepath.Dir(dir), root); err != nil {
		return err
	}
	if err := os.Mkdir(dir, dirMode); err != nil || like == root {
		return err
	}
	if err := takeOver(like, dir); err != nil {
		slog.Warn("a new folder has not all rights of the old one", "folder", dir, "old", like, "err", err)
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
