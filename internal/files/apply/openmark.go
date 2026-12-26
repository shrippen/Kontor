package apply

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// A change that retires files lays a mark into backup before it begins:
// backup/.kontor-open-7 for change 7. Unlike the mark of a library it goes
// again once the change is over. While the change is open, a folder without
// it is another one, such as the empty mount point of the disk.

// openPrefix starts the name of such a mark; the number of the change follows.
const openPrefix = model.OwnPrefix + "open-"

// MarkOpen lays the mark of a change and returns once it is on the disk.
func (w *Writer) MarkOpen(id int64) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	path, err := w.openMark(id)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, nil, fileMode); err != nil {
		return err
	}
	if err := syncFile(path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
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

func (w *Writer) openMark(id int64) (string, error) {
	return w.folders.Abs(model.Place{Root: model.RootBackup, Rel: openPrefix + strconv.FormatInt(id, 10)})
}
