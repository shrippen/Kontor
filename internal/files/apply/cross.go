package apply

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// A move to another file system. The file is there whole at every moment;
// what a crash leaves is told by the names:
//
//	                        source folder        target folder
//	planned                 01.flac
//	copied and compared     01.flac              .kontor-01.flac
//	source set aside        .kontor-moved-5e…    .kontor-01.flac
//	landed                  .kontor-moved-5e…    01.flac
//	source removed                               01.flac
//
// Source and target are never both there under their own names, so a file
// found beside the target is another one, and stays. One case is left: a
// program writes into the source after the copy has landed. Then the copy is
// taken back; if Kontor dies before that, or the disk fails meanwhile, both
// stay for the owner.

// asidePrefix starts the name of a source set aside; the rest is a hash of
// both ends of the step, so no other step takes the file for its own.
const asidePrefix = model.OwnPrefix + "moved-"

var (
	errNoCopy   = errors.New("moving to another file system needs rsync")
	errCopied   = errors.New("the copy differs from the source")
	errPlain    = errors.New("only a plain file can go to another file system")
	errReplaced = errors.New("the source changed during the move")
)

// UseCopy has the writer move files between file systems with copy: it
// makes a new file at to, with the time and the rights of from, and returns
// once it is on the disk. Without it such a move is refused.
func (w *Writer) UseCopy(copy func(from, to string) error) { w.copy = copy }

// carry moves a file to another file system.
func (w *Writer) carry(step model.Step, from, to string) error {
	if w.copy == nil {
		return fmt.Errorf("%w: %w", errNoCopy, unix.EXDEV)
	}
	there, err := files.Exists(to)
	if err != nil {
		return err
	}
	if there {
		return ErrExists
	}
	source, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !source.Mode().IsRegular() {
		return errPlain
	}

	half := temp(to)
	if err = w.copyWhole(step, from, half); err == nil {
		err = w.swap(step, source, from, to)
	}
	if err == nil {
		return nil
	}

	// The half tells settle that nothing has landed, so it goes last. It
	// may have filled the disk.
	undone := w.settle(step, from, to)
	if undone == nil {
		undone = removeAny(half)
	}
	return errors.Join(err, undone)
}

// copyWhole copies the file and compares the whole of both, also with what
// was planned.
func (w *Writer) copyWhole(step model.Step, from, half string) error {
	if err := removeAny(half); err != nil {
		return err
	}
	if err := w.copy(from, half); err != nil {
		return err
	}

	sum, err := scan.Sum(half)
	if err != nil {
		return err
	}
	same, err := hasSum(from, sum)
	if err != nil {
		return err
	}
	if !same || (step.FromSum != "" && sum != step.FromSum) {
		return errCopied
	}
	return nil
}

// swap puts the finished copy in place of the source, which was as source
// says before it was copied.
func (w *Writer) swap(step model.Step, source fs.FileInfo, from, to string) error {
	old := aside(step, from)
	if err := w.rename(from, old); err != nil {
		return err
	}
	if err := unchanged(source, old); err != nil {
		return err
	}
	half := temp(to)
	landed, err := os.Lstat(half)
	if err != nil {
		return err
	}
	if err := w.rename(half, to); err != nil {
		return err
	}
	// Another program may have had it open.
	if err := unchanged(source, old); err != nil {
		return errors.Join(err, w.unland(step, source, landed, old, to))
	}
	return w.discard(old)
}

// unland gives the copy its first name again, after another program wrote
// into the source: settle then takes the move for not done. It leaves the
// copy where it is unless the source is still that very file and the copy
// is, by its hash too, the one that landed.
func (w *Writer) unland(step model.Step, source, landed fs.FileInfo, old, to string) error {
	now, err := os.Lstat(old)
	if err != nil {
		return err
	}
	if !os.SameFile(source, now) || step.FromSum == "" {
		return nil
	}
	whole, err := hasSum(to, step.FromSum)
	if err != nil || !whole {
		return err
	}
	if err := unchanged(landed, to); err != nil {
		return err
	}
	return w.rename(to, temp(to))
}

// settle ends a move that broke off: once the copy has landed the source
// goes, else it gets its name back.
func (w *Writer) settle(step model.Step, from, to string) error {
	old := aside(step, from)
	there, err := files.Exists(old)
	if err != nil || !there {
		return err
	}

	landed, err := hasLanded(old, to)
	if err != nil {
		return err
	}
	if !landed {
		if err := w.rename(old, from); err != nil {
			return fmt.Errorf("%s goes back to %s: %w", old, from, err)
		}
		return nil
	}
	if err := syncDir(filepath.Dir(to)); err != nil {
		return err
	}
	return w.discard(old)
}

// hasLanded says whether to is the finished copy of old. While the copy
// still has its first name, a file at to is another one.
func hasLanded(old, to string) (bool, error) {
	half, err := files.Exists(temp(to))
	if err != nil || half {
		return false, err
	}
	there, err := files.Exists(to)
	if err != nil || !there {
		return false, err
	}
	sum, err := scan.Sum(to)
	if err != nil {
		return false, err
	}
	return hasSum(old, sum)
}

// discard removes a source that has landed.
func (w *Writer) discard(old string) error {
	if err := w.remove(old); err != nil {
		return err
	}
	return syncDir(filepath.Dir(old))
}

// aside is the name the source of a step waits under until it has landed.
func aside(step model.Step, from string) string {
	return filepath.Join(filepath.Dir(from), asidePrefix+shortHash(step.From.String()+"\x00"+step.To.String()))
}

// unchanged makes sure the file at path is the one source describes.
func unchanged(source fs.FileInfo, path string) error {
	now, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(source, now) || source.Size() != now.Size() || !source.ModTime().Equal(now.ModTime()) {
		return errReplaced
	}
	return nil
}

// removeAny removes a file of Kontor's own, if it is there.
func removeAny(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
