package apply

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// backup has two marks, both empty files. A folder without them is another one,
// such as the empty mount point of the disk. What has the name of a mark counts
// as one, also a link or a file of another user: it is never opened.
//
//	backup/.kontor-backup   stays, from the first change that retires on
//	backup/.kontor-open-7   only while change 7 is open

const (
	// backupName is the name of the lasting mark. As a temporary name it
	// would be that of a loose file "backup", which is no sound and never goes.
	backupName = model.OwnPrefix + "backup"
	// openPrefix starts the name of the other; the number of the change follows.
	openPrefix = model.OwnPrefix + "open-"
)

// MarkBackup lays the lasting mark if it is missing, and returns once it is on
// the disk. laid says that it was.
func (w *Writer) MarkBackup() (laid bool, err error) {
	if w.mode == ReadOnly {
		return false, ErrReadOnly
	}
	path, err := w.backupMark()
	if err != nil {
		return false, err
	}
	return lay(path)
}

// UnmarkBackup removes the lasting mark, only for who has just laid it.
func (w *Writer) UnmarkBackup() error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	path, err := w.backupMark()
	if err != nil {
		return err
	}
	return removeAny(path)
}

// MarkedBackup says whether backup has its lasting mark, and names the file. An
// error if the folder itself is not there.
func (w *Writer) MarkedBackup() (mark string, marked bool, err error) {
	if mark, err = w.backupMark(); err != nil {
		return "", false, err
	}
	marked, err = files.Exists(mark)
	return mark, marked, err
}

// MarkOpen lays the mark of a change and returns once it is on the disk.
func (w *Writer) MarkOpen(id int64) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	path, err := w.openMark(id)
	if err != nil {
		return err
	}
	_, err = lay(path)
	return err
}

// MarkedOpen says whether backup has the mark of a change, and names the file.
func (w *Writer) MarkedOpen(id int64) (mark string, marked bool, err error) {
	if mark, err = w.openMark(id); err != nil {
		return "", false, err
	}
	marked, err = files.Exists(mark)
	return mark, marked, err
}

// Unmark removes the mark of a change, if it is there.
func (w *Writer) Unmark(id int64) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	path, err := w.openMark(id)
	if err != nil {
		return err
	}
	return removeAny(path)
}

// OpenMarks are the numbers of the changes backup has a mark of.
func (w *Writer) OpenMarks() ([]int64, error) {
	dir, err := w.folders.Abs(model.Place{Root: model.RootBackup, Rel: "."})
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var out []int64
	for _, entry := range entries {
		number, marked := strings.CutPrefix(entry.Name(), openPrefix)
		if !marked {
			continue
		}
		if id, err := strconv.ParseInt(number, 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// lay creates an empty file where nothing is, so that it survives a power cut.
func lay(path string) (laid bool, err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return true, err
	}
	return true, syncDir(filepath.Dir(path))
}

func (w *Writer) backupMark() (string, error) { return w.inBackup(backupName) }

func (w *Writer) openMark(id int64) (string, error) {
	return w.inBackup(openPrefix + strconv.FormatInt(id, 10))
}

// inBackup names a mark without following it, should it be a link.
func (w *Writer) inBackup(name string) (string, error) {
	dir, err := w.folders.Abs(model.Place{Root: model.RootBackup, Rel: "."})
	return filepath.Join(dir, name), err
}
