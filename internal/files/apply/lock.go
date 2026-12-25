package apply

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"kontor/internal/model"
)

// ErrBusy means another writer holds the lock.
var ErrBusy = errors.New("another run of Kontor writes now")

// patience is what a writer does while another holds the lock.
type patience int

const (
	waitTurn patience = iota
	leave             // fail with ErrBusy
)

// Lock makes this the only writer, also against another Kontor process. It
// waits for its turn, then makes sure the folders are fit to write in.
func (w *Writer) Lock() (unlock func(), err error) { return w.lock(waitTurn) }

// TryLock is Lock without the wait: ErrBusy while another writer holds it.
func (w *Writer) TryLock() (unlock func(), err error) { return w.lock(leave) }

func (w *Writer) lock(wanted patience) (unlock func(), err error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}

	if err := makeDir(w.folders[model.RootTrash]); err != nil {
		return nil, err
	}
	if w.lockDir != "" {
		// Before the lock: folders that do not answer must not hold up the
		// other writers.
		if err := w.there(); err != nil {
			return nil, err
		}
		if err := makeDir(w.lockDir); err != nil {
			return nil, fmt.Errorf("lock: %w", err)
		}
	}
	unlock, err = w.hold(wanted)
	if err != nil {
		return nil, err
	}
	if err := w.probe(); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// Hold is Lock for a run that only reads: it keeps the writers out and leaves
// the library alone, which may not even be writable. While read-only nobody
// writes. It makes no folder: without that of the lock it fails with
// fs.ErrNotExist, and no writer runs, as each needs it.
func (w *Writer) Hold() (unlock func(), err error) { return w.hold(waitTurn) }

func (w *Writer) hold(wanted patience) (unlock func(), err error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}
	dir := cmp.Or(w.lockDir, w.folders[model.RootTrash])
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if err := wait(file, wanted); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock: %w", err)
	}
	// Closing the file gives the lock back.
	return func() { file.Close() }, nil
}

// Idle fails with ErrBusy while a writer holds the lock, of this process or another. It
// waits for none, makes and writes nothing and works in either mode. Without the folder of
// the lock no writer runs. If only the file is missing it fails with fs.ErrNotExist: the
// folder is an empty mount point, or somebody removed the file, maybe under a writer.
func (w *Writer) Idle() error {
	dir := cmp.Or(w.lockDir, w.folders[model.RootTrash])
	file, err := os.Open(filepath.Join(dir, lockName))
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	defer file.Close() // it gives the lock back

	err = unix.Flock(int(file.Fd()), unix.LOCK_SH|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}

// makeDir makes a trash that is not there yet.
func makeDir(dir string) error {
	if err := os.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// wait takes the lock on file, and says once when another run holds it:
// a scan of the whole library can take an hour.
func wait(file *os.File, wanted patience) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if !errors.Is(err, unix.EWOULDBLOCK) {
		return err
	}
	if wanted == leave {
		return ErrBusy
	}
	slog.Info("Kontor waits until its other run (a scan or a change) is done")
	return unix.Flock(int(file.Fd()), unix.LOCK_EX)
}
