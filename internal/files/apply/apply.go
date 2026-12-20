// Package apply is the only code that writes in inbox, library and trash.
// It carries out one step at a time and tells which state a step is in, so
// a change can be finished after a crash. Each step is atomic:
//
//	copy  From ─► .kontor-name ─► tags ─► read tags and sound back ─► rename to To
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
	"strings"

	"go.senan.xyz/taglib"
	"golang.org/x/sys/unix"

	"kontor/internal/files"
	"kontor/internal/files/audio"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

const (
	dirMode  = 0o755
	fileMode = 0o644
	lockName = ".lock"

	probeName = scan.TempPrefix + "probe"
)

// MarkName is the file that marks the library as the one Kontor knows.
const MarkName = ".kontor-library"

var (
	ErrReadOnly = errors.New("read-only mode: no music file is changed")
	ErrExists   = errors.New("target exists")
	ErrVerify   = errors.New("tags read back differ from the tags written")
	ErrSound    = errors.New("writing the tags damaged the sound (disk full?)")
	ErrPeople   = errors.New("a role in the list of people would be lost")
	ErrFolder   = errors.New("music folder is not there")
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
	Lost    Status = "lost"    // not done, and From is gone or another file
	Foreign Status = "foreign" // To is there, but not from this step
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

// Lock makes this the only writer, also against another Kontor process. It
// waits for its turn, then makes sure the folders are fit to write in.
func (w *Writer) Lock() (unlock func(), err error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}

	trash := w.folders[model.RootTrash]
	if err := os.Mkdir(trash, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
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
	if err := w.probe(); err != nil {
		file.Close()
		return nil, err
	}
	// Closing the file gives the lock back.
	return func() { file.Close() }, nil
}

// probe checks that all folders are there and that a file can go from the
// library to the trash by renaming, which undo relies on.
func (w *Writer) probe() error {
	for root, dir := range w.folders {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: %s (%s)", ErrFolder, dir, root)
		}
	}

	from := filepath.Join(w.folders[model.RootLibrary], probeName)
	to := filepath.Join(w.folders[model.RootTrash], probeName)
	if err := os.WriteFile(from, nil, fileMode); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		_ = os.Remove(from)
		return fmt.Errorf("library and trash must share a file system: %w", err)
	}
	return os.Remove(to)
}

// Mark reads the mark that tells this library from an empty mount point or
// another library, or "" if there is none yet.
func (w *Writer) Mark() (string, error) {
	mark, err := os.ReadFile(filepath.Join(w.folders[model.RootLibrary], MarkName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(mark)), err
}

// SetMark writes the mark.
func (w *Writer) SetMark(mark string) error {
	return os.WriteFile(filepath.Join(w.folders[model.RootLibrary], MarkName), []byte(mark+"\n"), fileMode)
}

// Status compares the files of a step with what it expects.
func (w *Writer) Status(step model.Step) (Status, error) {
	from, to, err := w.ends(step)
	if err != nil {
		return "", err
	}
	fromThere, err := exists(from)
	if err != nil {
		return "", err
	}
	toThere, err := exists(to)
	if err != nil {
		return "", err
	}

	if toThere {
		// A copy leaves From behind, a move does not.
		if step.Kind == model.StepMove && fromThere {
			return Foreign, nil
		}
		return choose(After, Foreign)(w.arrived(step, from, to))
	}
	if !fromThere {
		return Lost, nil
	}
	return choose(Before, Lost)(hasSum(from, step.FromSum))
}

func choose(yes, no Status) func(bool, error) (Status, error) {
	return func(fits bool, err error) (Status, error) {
		if err != nil {
			return "", err
		}
		if fits {
			return yes, nil
		}
		return no, nil
	}
}

// arrived tells whether To is what the step wrote. After a crash its hash
// may be missing: then tags and sound must do.
func (w *Writer) arrived(step model.Step, from, to string) (bool, error) {
	switch {
	case step.ToSum != "":
		return hasSum(to, step.ToSum)
	case step.Kind == model.StepMove || len(step.After) == 0:
		return hasSum(to, step.FromSum)
	}

	// What cannot be read is not ours.
	if differs, err := differing(to, step.After); differs != "" || err != nil {
		return false, nil
	}
	fits, err := sameSound(from, to)
	return fits && err == nil, nil
}

// Sum returns the hash of a whole file.
func (w *Writer) Sum(place model.Place) (string, error) {
	return scan.SumAt(w.folders, place)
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

func hasSum(path, want string) (bool, error) {
	got, err := scan.Sum(path)
	return err == nil && got == want, err
}

func sameSound(a, b string) (bool, error) {
	soundA, err := audio.Sum(a)
	if err != nil {
		return false, err
	}
	soundB, err := audio.Sum(b)
	return err == nil && soundA == soundB, err
}

// differing names a tag that has other values in the file, or "".
func differing(path string, tags model.Tags) (string, error) {
	if len(tags) == 0 {
		return "", nil
	}
	now, err := scan.Tags(path)
	if err != nil {
		return "", err
	}
	for name, values := range tags {
		if !sameValues(name, now[name], values) {
			return name, nil
		}
	}
	return "", nil
}

// peopleTags maps the roles TagLib knows in ID3's lists of people to their
// tags. Any other role of TMCL is "PERFORMER:" and the role.
var peopleTags = map[string]string{
	"arranger": "ARRANGER",
	"dj-mix":   "DJMIXER",
	"engineer": "ENGINEER",
	"mix":      "MIXER",
	"producer": "PRODUCER",
}

const performer = "PERFORMER:"

// sameValues compares two tags. ID3 writes several people as one text,
// "Bob, Al", and TagLib takes that apart again: the same people.
func sameValues(name string, a, b []string) bool {
	if slices.Equal(a, b) {
		return true
	}
	isPeople := strings.HasPrefix(name, performer)
	for _, tag := range peopleTags {
		isPeople = isPeople || tag == name
	}
	return isPeople && slices.Equal(people(a), people(b))
}

func people(values []string) (out []string) {
	for person := range strings.SplitSeq(strings.Join(values, ","), ",") {
		out = append(out, strings.TrimSpace(person))
	}
	return out
}

// checkPeople makes sure no role is lost that the change does not remove.
func checkPeople(from, half string, tags model.Tags) error {
	before, err := audio.Roles(from)
	if err != nil {
		return err
	}
	after, err := audio.Roles(half)
	if err != nil {
		return err
	}
	for _, role := range before {
		tag, known := peopleTags[role]
		if !known {
			tag = performer + strings.ToUpper(role)
		}
		values, changes := tags[tag]
		if removed := changes && len(values) == 0; removed || slices.Contains(after, role) {
			continue
		}
		return fmt.Errorf("%w: %q", ErrPeople, role)
	}
	return nil
}

func copyTagged(from, to string, tags model.Tags) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	half := temp(to)
	if err := prepare(from, half, tags); err != nil {
		return err
	}
	return rename(half, to)
}

// prepare writes a complete, checked copy with the new tags. TagLib writes
// into the file itself, so it must never get the original.
func prepare(from, half string, tags model.Tags) error {
	if err := copyFile(from, half); err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}

	if err := taglib.WriteTags(half, tags, 0); err != nil {
		return err
	}
	differs, err := differing(half, tags)
	if err != nil {
		return err
	}
	if differs != "" {
		return fmt.Errorf("%w: %s", ErrVerify, differs)
	}
	if err := checkPeople(from, half, tags); err != nil {
		return err
	}
	if err := syncFile(half); err != nil {
		return err
	}

	// TagLib says nothing when the disk is full.
	fits, err := sameSound(from, half)
	if err != nil {
		return err
	}
	if !fits {
		return ErrSound
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode)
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

// prune removes the folders that became empty, up to the root. A link to a
// folder stays.
func (w *Writer) prune(root model.Root, dir string) error {
	for dir != w.folders[root] {
		err := unix.Rmdir(dir)
		if errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTDIR) {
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
