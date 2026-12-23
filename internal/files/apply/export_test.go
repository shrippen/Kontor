package apply

import "golang.org/x/sys/unix"

// Temp is temp for the tests.
var Temp = temp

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
