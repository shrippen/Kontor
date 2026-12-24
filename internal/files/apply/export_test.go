package apply

import (
	"os"

	"golang.org/x/sys/unix"
)

// Temp is temp for the tests.
var Temp = temp

// HookRmdir lets a test stand before each removal of a folder: what refuse
// returns is what the disk says, unless nil.
func (w *Writer) HookRmdir(refuse func(dir string) error) {
	removing := w.rmdir
	w.rmdir = func(dir string) error {
		if err := refuse(dir); err != nil {
			return err
		}
		return removing(dir)
	}
}

// HookChown lets a test stand before each change of an owner or group.
func (w *Writer) HookChown(refuse func(path string, uid, gid int) error) {
	changing := w.chown
	w.chown = func(path string, uid, gid int) error {
		if err := refuse(path, uid, gid); err != nil {
			return err
		}
		return changing(path, uid, gid)
	}
}

// DropSetgid has the disk take setgid away without a word, as Linux does for a
// user who is not in the group.
func (w *Writer) DropSetgid() {
	w.chmod = func(path string, mode os.FileMode) error {
		return os.Chmod(path, mode&^os.ModeSetgid)
	}
}

// Hook lets a test stand between a move and the disk: around gets each
// rename, copy and removal, and apart says which paths are to count as on
// two file systems. Call it after UseCopy.
func (w *Writer) Hook(apart func(a, b string) bool, around func(kind, path string, do func() error) error) {
	copying, renaming, removing := w.copy, w.rename, w.remove
	if copying != nil {
		w.copy = func(from, to string) error {
			return around("copy", to, func() error { return copying(from, to) })
		}
	}
	w.rename = func(from, to string) error {
		if apart(from, to) {
			return unix.EXDEV
		}
		return around("rename", to, func() error { return renaming(from, to) })
	}
	w.remove = func(path string) error {
		return around("remove", path, func() error { return removing(path) })
	}
}
