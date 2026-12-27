package apply

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"

	"kontor/internal/files"
	"kontor/internal/model"
)

// uploadPrefix starts the name of a folder that is not complete yet; as
// every hidden one, no scan sees it.
const uploadPrefix = model.OwnPrefix + "upload-"

// Incoming is a folder on its way from the browser into the inbox (E-15):
//
//	File, File ... ─► inbox/.kontor-upload-123/ ─► Land: rename to inbox/auto/Fog
//	                                            └► Drop: gone, nothing landed
//
// It holds a lock on its folder while it is written, which tells it from
// one a crash left behind.
type Incoming struct {
	folders files.Folders
	dir     string
	held    *os.File // nil without a lock
	landed  bool
}

// receiving keeps Receive from taking a folder just made, and not yet
// locked, for one left behind.
var receiving sync.Mutex

// Receive starts an incoming folder. The caller always calls Drop at the
// end. What a crash left of earlier ones is removed: half of what the
// owner still has where it came from.
func (w *Writer) Receive() (*Incoming, error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}
	receiving.Lock()
	defer receiving.Unlock()

	inbox := w.folders[model.RootInbox]
	sweep(inbox)

	dir, err := os.MkdirTemp(inbox, uploadPrefix+"*")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s (%s)", ErrFolder, inbox, model.RootInbox)
	}
	if err != nil {
		return nil, err
	}
	// A network file system may have no lock for a folder: then sweep gets
	// none either and leaves all of them alone.
	held, err := hold(dir)
	if err != nil {
		slog.Info("an upload that breaks off in a crash will stay in the inbox, hidden", "err", err)
	}
	return &Incoming{folders: w.folders, dir: dir, held: held}, nil
}

// sweep removes the incoming folders nobody writes to any more.
func sweep(inbox string) {
	left, err := filepath.Glob(filepath.Join(inbox, uploadPrefix+"*"))
	if err != nil {
		return
	}
	for _, dir := range left {
		held, err := hold(dir)
		if err != nil {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("remove an unfinished upload", "path", dir, "err", err)
		}
		held.Close()
	}
}

// hold locks a folder; it fails when another one holds it, or where the
// file system has no locks.
func hold(dir string) (*os.File, error) {
	file, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock %s: %w", dir, err)
	}
	return file, nil
}

// File writes one file of the folder, e.g. "CD1/01.flac", until data ends.
// It never replaces one that came before.
func (in *Incoming) File(rel string, data io.Reader) error {
	if !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: %q", files.ErrOutside, rel)
	}
	to := filepath.Join(in.dir, rel)
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrExists, rel)
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, data)
	return errors.Join(err, out.Sync(), out.Close())
}

// Hold keeps data, until it ends, in a file without a name on the disk of the
// inbox: a ZIP can only be read as a whole. It is gone once it is closed.
func (in *Incoming) Hold(data io.Reader) (*os.File, error) {
	out, err := os.CreateTemp(in.dir, uploadPrefix+"*")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(out.Name()); err != nil {
		return nil, errors.Join(err, out.Close())
	}
	if _, err := io.Copy(out, data); err != nil {
		return nil, errors.Join(err, out.Close())
	}
	return out, nil
}

// Land gives the complete folder its place in the inbox, which must be free.
func (in *Incoming) Land(to model.Place) error {
	if to.Root != model.RootInbox {
		return fmt.Errorf("%w: %s is not in the inbox", files.ErrOutside, to)
	}
	abs, err := in.folders.Abs(to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), dirMode); err != nil {
		return err
	}
	// MkdirTemp makes it for this user only.
	if err := os.Chmod(in.dir, dirMode); err != nil {
		return err
	}
	if err := syncTree(in.dir); err != nil {
		return err
	}
	if err := rename(in.dir, abs); err != nil {
		return err
	}
	in.landed = true
	return nil
}

// syncTree makes the names in a folder and those below it survive a power
// cut; File did so for what the files hold.
func syncTree(dir string) error {
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return syncDir(path)
	})
}

// Drop ends it: a folder that did not land is removed.
func (in *Incoming) Drop() error {
	if in.held != nil {
		defer in.held.Close()
	}
	if in.landed {
		return nil
	}
	return os.RemoveAll(in.dir)
}
