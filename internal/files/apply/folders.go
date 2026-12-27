package apply

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"

	"kontor/internal/files"
	"kontor/internal/model"
)

// folderBits are the rights of a folder that a new one takes over.
const folderBits = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

const (
	// ownMode is what the owner may always: Kontor writes in the folder next. A
	// new folder has no more until it has its group.
	ownMode = 0o700
	// groupBits and otherBits are what the group and all others may.
	groupBits, otherBits = 0o070, 0o007

	// aclName is where the disk keeps who else may use a folder.
	aclName = "system.posix_acl_access"
)

// foldersFor makes the folders a moved file goes to. Those of a book that gets
// another place are like the ones they stand for, and new ones above it like the
// one they are made in: other programs may write in them by their group.
//
//	Ann/[Fog]/CD1/1.mp3 ─► Bob/Rain/Fog/CD1/1.mp3   CD1 like CD1, Fog like [Fog], Rain like Bob
func (w *Writer) foldersFor(step model.Step, from, to string) error {
	if step.Depth == 0 {
		return os.MkdirAll(filepath.Dir(to), dirMode)
	}
	return w.makeLike(filepath.Dir(from), filepath.Dir(to), step.Depth)
}

// makeLike makes a folder and those above it that are missing: the lowest depth
// ones like those of the other path, the rest like the one above.
func (w *Writer) makeLike(like, dir string, depth int) error {
	if there, err := files.Exists(dir); err != nil || there {
		return err
	}
	above := filepath.Dir(dir)
	if err := w.makeLike(filepath.Dir(like), above, depth-1); err != nil {
		return err
	}
	if err := os.Mkdir(dir, ownMode); err != nil {
		return err
	}
	if depth <= 0 {
		like = above
	}
	if err := w.takeOver(like, dir); err != nil {
		slog.Warn("a new folder has not all rights it should", "folder", dir, "like", like, "err", err)
	}
	return nil
}

// takeOver gives a new folder owner, group and rights of another, as far as the
// disk lets Kontor, and to nobody more than he had there. If the owner cannot be
// given, Kontor's user is it.
func (w *Writer) takeOver(like, dir string) error {
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	mode := info.Mode()&folderBits | ownMode
	wanted := mode
	var foreign error // the group stays Kontor's
	if at, ok := info.Sys().(*syscall.Stat_t); ok {
		// Only root gives a folder away; the group may work without.
		if w.chown(dir, int(at.Uid), int(at.Gid)) != nil {
			foreign = w.chown(dir, -1, int(at.Gid))
		}
	}
	if foreign != nil {
		mode = closed(mode) &^ fs.ModeSetgid
	}
	// Kontor's user is not in that group: worth a warning only if the folder
	// gets fewer rights for it.
	if errors.Is(foreign, unix.EPERM) {
		foreign = notInGroup(dir, foreign, wanted, mode)
	}
	var cut error
	if full := mode; hasACL(like) || hasACL(dir) {
		mode = closed(full)
		if mode != full {
			cut = fmt.Errorf("%v instead of %v because of an ACL", mode|fs.ModeDir, full|fs.ModeDir)
		}
	}
	return errors.Join(foreign, cut, w.setMode(dir, mode)) // last: a new owner may clear the bits
}

// notInGroup is what to tell of a group that could not be given: nothing where
// the folder has the rights it should.
func notInGroup(dir string, err error, wanted, got fs.FileMode) error {
	if wanted == got {
		slog.Debug("a new folder keeps the group of Kontor", "folder", dir, "err", err)
		return nil
	}
	return fmt.Errorf("the user of Kontor is not in its group, so %v instead of %v: %w", got|fs.ModeDir, wanted|fs.ModeDir, err)
}

// setMode sets the rights of a folder and looks whether it has them: without
// root, Linux drops setgid without an error if Kontor is not in the group.
func (w *Writer) setMode(dir string, mode fs.FileMode) error {
	if err := w.chmod(dir, mode); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if got := info.Mode() & folderBits; got != mode {
		return fmt.Errorf("the disk made %v of %v", got|fs.ModeDir, mode|fs.ModeDir)
	}
	return nil
}

// closed leaves group and others only what both may: who was in the one may be
// in the other now.
func closed(mode fs.FileMode) fs.FileMode {
	both := (mode & groupBits >> 3) & (mode & otherBits)
	return mode&^(groupBits|otherBits) | both<<3 | both
}

// hasACL says whether a folder has an ACL: the bits of the group are then the
// most anybody named in it may, not what the group may.
func hasACL(dir string) bool {
	_, err := unix.Getxattr(dir, aclName, nil)
	return !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.ENOTSUP)
}
