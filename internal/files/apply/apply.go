// Package apply is the only code that writes in inbox, library and trash.
// It carries out one step at a time and tells which state a step is in, so
// a change can be finished after a crash. Each step is atomic:
//
//	copy  From ─► .kontor-name ─► tags ─► read back ─► rename to To
//	tags  file ─► .kontor-name ─► tags ─► read back ─► rename over file
//	move  rename, never over an existing file
package apply

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"go.senan.xyz/taglib"
	"golang.org/x/sys/unix"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

const (
	dirMode  = 0o755
	fileMode = 0o644
	lockName = ".lock"
)

var (
	ErrReadOnly = errors.New("read-only mode: no music file is changed")
	ErrExists   = errors.New("target exists")
	ErrVerify   = errors.New("tags read back differ from the tags written")
)

// Mode is the read-only switch.
type Mode int

const (
	ReadOnly Mode = iota
	Writable
)

// Status is where a step stands on disk.
type Status string

const (
	Before  Status = "before"  // not yet done
	After   Status = "after"   // done
	Foreign Status = "foreign" // neither: someone else changed the files
)

// Writer carries out steps below its folders.
type Writer struct {
	folders files.Folders
	mode    Mode
}

// New returns a writer; in mode ReadOnly it refuses every step.
func New(folders files.Folders, mode Mode) *Writer {
	return &Writer{folders: folders, mode: mode}
}

// Lock makes this the only writer, also against another Kontor process.
// It waits for its turn.
func (w *Writer) Lock() (unlock func(), err error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}

	trash := w.folders[model.RootTrash]
	if err := os.MkdirAll(trash, dirMode); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(trash, lockName), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock: %w", err)
	}
	// Closing the file gives the lock back.
	return func() { file.Close() }, nil
}

// Status compares the files of a step with what it expects.
func (w *Writer) Status(step model.Step) (Status, error) {
	from, to, err := w.ends(step)
	if err != nil {
		return "", err
	}

	if step.Kind == model.StepTags {
		return tagStatus(from, step)
	}

	fromThere, err := exists(from)
	if err != nil {
		return "", err
	}
	toThere, err := exists(to)
	if err != nil {
		return "", err
	}

	// A copy leaves From behind, a move does not.
	if toThere && (step.Kind == model.StepCopy || !fromThere) {
		return expect(After, to, step, After)
	}
	if fromThere && !toThere {
		return expect(Before, from, step, Before)
	}
	return Foreign, nil
}

// Do carries out one step.
func (w *Writer) Do(step model.Step) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	from, to, err := w.ends(step)
	if err != nil {
		return err
	}

	switch step.Kind {
	case model.StepCopy:
		err = copyTagged(from, to, step.After)
	case model.StepMove:
		err = w.move(step.From.Root, from, to)
	case model.StepTags:
		err = retag(from, step.After)
	default:
		err = fmt.Errorf("unknown step %q", step.Kind)
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w", step.Kind, step.To, err)
	}
	return nil
}

// Clean removes what an interrupted step may have left half written.
func (w *Writer) Clean(step model.Step) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	_, to, err := w.ends(step)
	if err != nil {
		return err
	}
	if err := os.Remove(temp(to)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return w.prune(step.To.Root, filepath.Dir(to))
}

func (w *Writer) ends(step model.Step) (from, to string, err error) {
	if from, err = w.folders.Abs(step.From); err != nil {
		return "", "", err
	}
	if to, err = w.folders.Abs(step.To); err != nil {
		return "", "", err
	}
	return from, to, nil
}

// expect returns want if the file fits the step, else Foreign. The size is
// known only for an untouched From and for a copy without new tags.
func expect(want Status, path string, step model.Step, side Status) (Status, error) {
	tags := step.Before
	sameSize := side == Before
	if side == After && step.Kind == model.StepCopy {
		tags = step.After
		sameSize = len(step.After) == 0
	}

	if sameSize && step.Size > 0 {
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if info.Size() != step.Size {
			return Foreign, nil
		}
	}

	fits, err := holds(path, tags)
	if err != nil {
		return "", err
	}
	if !fits {
		return Foreign, nil
	}
	return want, nil
}

func tagStatus(path string, step model.Step) (Status, error) {
	there, err := exists(path)
	if err != nil {
		return "", err
	}
	if !there {
		return Foreign, nil
	}

	for _, side := range []struct {
		status Status
		tags   model.Tags
	}{{After, step.After}, {Before, step.Before}} {
		fits, err := holds(path, side.tags)
		if err != nil {
			return "", err
		}
		if fits {
			return side.status, nil
		}
	}
	return Foreign, nil
}

// holds tells whether the file has exactly these values for these tags.
func holds(path string, tags model.Tags) (bool, error) {
	if len(tags) == 0 {
		return true, nil
	}
	now, err := scan.Tags(path)
	if err != nil {
		return false, err
	}
	for name, values := range tags {
		if !slices.Equal(now[name], values) {
			return false, nil
		}
	}
	return true, nil
}

func copyTagged(from, to string, tags model.Tags) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	half := temp(to)
	if err := prepare(from, half, fileMode, tags); err != nil {
		return err
	}
	return rename(half, to)
}

func retag(path string, tags model.Tags) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	half := temp(path)
	if err := prepare(path, half, info.Mode().Perm(), tags); err != nil {
		return err
	}
	if err := os.Rename(half, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// prepare writes a complete, checked copy with the new tags. TagLib writes
// into the file itself, so it must never get the original.
func prepare(from, half string, mode fs.FileMode, tags model.Tags) error {
	if err := copyFile(from, half, mode); err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}

	if err := taglib.WriteTags(half, tags, 0); err != nil {
		return err
	}
	fits, err := holds(half, tags)
	if err != nil {
		return err
	}
	if !fits {
		return ErrVerify
	}
	return syncFile(half)
}

func copyFile(from, to string, mode fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (w *Writer) move(root model.Root, from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	if err := rename(from, to); err != nil {
		return err
	}
	return w.prune(root, filepath.Dir(from))
}

// prune removes the folders that became empty, up to the root.
func (w *Writer) prune(root model.Root, dir string) error {
	for dir != w.folders[root] {
		err := os.Remove(dir)
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
			return nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		dir = filepath.Dir(dir)
	}
	return nil
}

// rename never replaces a file. Network file systems lack the flag for it;
// there a check must do, Kontor is the only writer.
func rename(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		there, checkErr := exists(to)
		if checkErr != nil {
			return checkErr
		}
		if there {
			return ErrExists
		}
		err = os.Rename(from, to)
	}
	if errors.Is(err, fs.ErrExist) {
		return ErrExists
	}
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(to))
}

func temp(path string) string {
	return filepath.Join(filepath.Dir(path), scan.TempPrefix+filepath.Base(path))
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func syncFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}

// syncDir makes a rename survive a power cut.
func syncDir(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer file.Close()

	if err := file.Sync(); err != nil && !errors.Is(err, unix.EINVAL) {
		return err
	}
	return nil
}
