// Package apply is the only code that writes in inbox, library and trash.
// It carries out one step at a time and tells which state a step is in, so
// a change can be finished after a crash. Each step is atomic:
//
//	copy  From ─► .kontor-name ─► tags, pictures ─► read tags and sound back ─► rename to To
//	move  rename, never over an existing file; to another file system see cross.go
//	write content ─► .kontor-name ─► rename to To
package apply

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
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

	probeName = model.OwnPrefix + "probe"

	// longPrefix starts the temporary name of a file with a long name.
	longPrefix = model.OwnPrefix + "long-"
	// longestPlain is the longest name, in bytes, that still gets the prefix
	// in front: most file systems take 255 bytes, encrypted ones (eCryptfs)
	// 143.
	longestPlain = 128
	longestExt   = 16
	// hashLength is how many bytes of a hash a file name has.
	hashLength = 16

	// maxImages bounds the pictures taken out of one file.
	maxImages = 64
)

var (
	ErrReadOnly = errors.New("read-only mode: no music file is changed")
	ErrExists   = errors.New("target exists")
	ErrLink     = errors.New("a link cannot go to the trash; put the file itself there")
	ErrVerify   = errors.New("tags read back differ from the tags written")
	errImages   = fmt.Errorf("more than %d pictures", maxImages)
	errSound    = errors.New("writing the tags damaged the sound (disk full?)")
	errContent  = errors.New("the content to write is not the one planned")
	ErrPeople   = errors.New("a role in the list of people would be lost")
	// ErrOdd means TagLib would damage a tag it is not asked to change.
	ErrOdd    = errors.New("this file has a tag that writing would change, double or lose")
	ErrFolder = errors.New("music folder is not there")
	errWork   = errors.New("the folder of joined books is only copied from")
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
	copy    func(from, to string) error // see UseCopy; nil without
	lockDir string                      // see LockIn; "": the trash
	twins   twins                       // see DropTwins
	lanes   []string                    // see KeepLanes
	// What a move does on disk; tests let it fail.
	rename func(from, to string) error
	remove func(path string) error
	rmdir  func(path string) error
	chown  func(path string, uid, gid int) error
	chmod  func(path string, mode os.FileMode) error
}

// twins is what becomes of a tag another program keeps under the name of one
// Kontor writes or removes, in a namespace of its own.
type twins int

const (
	keepTwins twins = iota
	dropTwins
)

// New returns a writer; in mode ReadOnly it refuses every step.
func New(folders files.Folders, mode Mode) *Writer {
	return &Writer{folders: folders, mode: mode, rename: rename, remove: os.Remove, rmdir: unix.Rmdir, chown: os.Lchown, chmod: os.Chmod}
}

// LockIn has the writer take its lock in another folder than its own trash,
// that of a writer with the same inbox: only one of them writes at a time.
// As there is one lock for all, no two can wait for each other.
func (w *Writer) LockIn(dir string) { w.lockDir = dir }

// DropTwins has the writer remove what other programs say under the names of
// the tags it writes or removes: audiobookshelf would read "PART" of tone.
func (w *Writer) DropTwins() { w.twins = dropTwins }

// KeepLanes has these folders of the inbox, such as "auto/Audiobooks", stay
// when nothing is left in them, as its lanes do.
func (w *Writer) KeepLanes(folders []string) {
	for _, folder := range folders {
		w.lanes = append(w.lanes, filepath.Join(w.folders[model.RootInbox], folder))
	}
}

// Lock makes this the only writer, also against another Kontor process. It
// waits for its turn, then makes sure the folders are fit to write in.
func (w *Writer) Lock() (unlock func(), err error) {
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
	unlock, err = w.Hold()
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
func (w *Writer) Hold() (unlock func(), err error) {
	if w.mode == ReadOnly {
		return nil, ErrReadOnly
	}
	dir := cmp.Or(w.lockDir, w.folders[model.RootTrash])
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if err := wait(file); err != nil {
		file.Close()
		return nil, fmt.Errorf("lock: %w", err)
	}
	// Closing the file gives the lock back.
	return func() { file.Close() }, nil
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
func wait(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if !errors.Is(err, unix.EWOULDBLOCK) {
		return err
	}
	slog.Info("Kontor waits until its other run (a scan or a change) is done")
	return unix.Flock(int(file.Fd()), unix.LOCK_EX)
}

// probe checks that all folders are there and that a file can go from the
// library to the trash, which undo relies on.
func (w *Writer) probe() error {
	if err := w.there(); err != nil {
		return err
	}
	return w.Trashable(model.RootLibrary)
}

// there checks that all folders are there, but for that of the joined books:
// taking a book back does not need it.
func (w *Writer) there() error {
	for root, dir := range w.folders {
		if root == model.RootWork {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: %s (%s)", ErrFolder, dir, root)
		}
	}
	return nil
}

// Trashable checks that a file can go from root to the trash: by renaming,
// or by copying if they are on two file systems.
// Not part of Lock for the inbox: the watch would see each probe there and
// start the next pass.
func (w *Writer) Trashable(root model.Root) error {
	from := filepath.Join(w.folders[root], probeName)
	to := filepath.Join(w.folders[model.RootTrash], probeName)
	if err := os.WriteFile(from, nil, fileMode); err != nil {
		return err
	}
	// A crash may have left the last one there.
	if err := removeAny(to); err != nil {
		return err
	}
	err := w.rename(from, to)
	if err == nil {
		return os.Remove(to)
	}
	if err := os.Remove(from); err != nil {
		return err
	}
	if !errors.Is(err, unix.EXDEV) {
		return fmt.Errorf("%s to trash: %w", root, err)
	}
	if w.copy == nil {
		return fmt.Errorf("%s and trash are on two file systems: %w: %w", root, errNoCopy, err)
	}
	return nil
}

// Mark reads the mark that tells this library from an empty mount point or
// another library, or "" if there is none yet.
func (w *Writer) Mark() (string, error) { return scan.Mark(w.folders) }

// SetMark writes the mark.
func (w *Writer) SetMark(mark string) error {
	return os.WriteFile(filepath.Join(w.folders[model.RootLibrary], scan.MarkName), []byte(mark+"\n"), fileMode)
}

// Status compares the files of a step with what it expects.
func (w *Writer) Status(step model.Step) (Status, error) {
	if step.Kind == model.StepWrite {
		return w.written(step)
	}
	from, to, err := w.ends(step)
	if err != nil {
		return "", err
	}
	fromThere, err := files.Exists(from)
	if err != nil {
		return "", err
	}
	toThere, err := files.Exists(to)
	if err != nil {
		return "", err
	}

	if toThere {
		if step.Kind == model.StepMove && fromThere {
			return besideMoved(step, to)
		}
		return choose(After, Foreign)(w.arrived(step, from, to))
	}
	if !fromThere {
		return Lost, nil
	}
	if step.Kind == model.StepMove {
		if err := movable(from, step.To.Root); err != nil {
			return "", err
		}
	}
	return choose(Before, Lost)(hasSum(from, step.FromSum))
}

// besideMoved is Status of a move with both files there. A move leaves no
// From behind, unless the log knows it is done and To is what it wrote:
// then another file took the place of From, as a new file takes the place
// of a replaced one, even if it is byte for byte the same.
func besideMoved(step model.Step, to string) (Status, error) {
	done, err := hasSum(to, step.ToSum)
	if step.ToSum == "" || !done || err != nil {
		return Foreign, err
	}
	return After, nil
}

// movable refuses a link that is to go to the trash: there it may lead
// nowhere, or out of the folders, and could not come back.
func movable(path string, to model.Root) error {
	if to != model.RootTrash {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrLink, path)
	}
	return nil
}

// written is Status of a write step: it has no source, FromSum is the hash
// of the content.
func (w *Writer) written(step model.Step) (Status, error) {
	to, err := w.folders.Abs(step.To)
	if err != nil {
		return "", err
	}
	there, err := files.Exists(to)
	if err != nil {
		return "", err
	}
	if !there {
		return Before, nil
	}
	return choose(After, Foreign)(hasSum(to, step.FromSum))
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
	case step.Kind == model.StepMove || (len(step.After) == 0 && step.Images != model.ImagesDrop):
		return hasSum(to, step.FromSum)
	}

	// What cannot be read is not ours.
	if step.Images == model.ImagesDrop {
		count, err := imageCount(to)
		if count != 0 || err != nil {
			return false, nil
		}
	}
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
		err = copyTagged(from, to, step.After, step.Images, w.twins)
	case model.StepMove:
		err = w.move(step, from, to)
	case model.StepWrite:
		// A step read without its content would write an empty file.
		if model.ContentSum(step.Content) != step.FromSum {
			err = errContent
			break
		}
		err = writeNew(to, step.Content)
	default:
		err = fmt.Errorf("unknown step %q", step.Kind)
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w", step.Kind, step.To, err)
	}
	return nil
}

// Clean removes what an interrupted step may have left half written, and
// ends a move that broke off between two file systems: done or not begun.
// What Status says of such a step holds only after it.
func (w *Writer) Clean(step model.Step) error {
	if w.mode == ReadOnly {
		return ErrReadOnly
	}
	from, to, err := w.ends(step)
	if err != nil {
		return err
	}
	if step.Kind == model.StepMove {
		if err := w.settle(step, from, to); err != nil {
			return err
		}
		if err := w.prune(step.From.Root, filepath.Dir(from)); err != nil {
			return err
		}
	}
	if err := removeAny(temp(to)); err != nil {
		return err
	}
	return w.prune(step.To.Root, filepath.Dir(to))
}

func (w *Writer) ends(step model.Step) (from, to string, err error) {
	taken := step.From.Root == model.RootWork && step.Kind != model.StepCopy
	if taken || step.To.Root == model.RootWork {
		return "", "", fmt.Errorf("%w: %s", errWork, step.To)
	}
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
		if !audio.SameValues(name, now[name], values) {
			return name, nil
		}
	}
	return "", nil
}

func copyTagged(from, to string, tags model.Tags, images model.ImageAction, others twins) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	half := temp(to)
	if err := prepare(from, half, tags, images, others); err != nil {
		return err
	}
	return rename(half, to)
}

// prepare writes a complete, checked copy with the new tags and, if asked,
// without pictures. TagLib writes into the file itself, so it must never
// get the original.
func prepare(from, half string, tags model.Tags, images model.ImageAction, others twins) error {
	if err := copyFile(from, half); err != nil {
		return err
	}
	if len(tags) == 0 && images != model.ImagesDrop {
		return nil
	}

	if err := retag(from, half, tags, others); err != nil {
		return err
	}
	if images == model.ImagesDrop {
		if err := dropImages(half); err != nil {
			return err
		}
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
		return errSound
	}
	return nil
}

// tagError is what went wrong with which tag.
type tagError struct {
	why error
	tag string
}

func (e *tagError) Error() string { return fmt.Sprintf("%v: %q", e.why, e.tag) }
func (e *tagError) Unwrap() error { return e.why }

// retag writes the tags into the copy and reads them back.
func retag(from, half string, tags model.Tags, others twins) error {
	if len(tags) == 0 {
		return nil
	}

	var dropped []string
	if others == dropTwins {
		var err error
		if dropped, err = audio.DropTwins(half, tags); err != nil {
			return err
		}
	}
	if err := taglib.WriteTags(half, tags, 0); err != nil {
		return err
	}
	odd, err := audio.OddItem(from, half, tags, dropped)
	if err != nil {
		return err
	}
	if odd != "" {
		return &tagError{ErrOdd, odd}
	}
	differs, err := differing(half, tags)
	if err != nil {
		return err
	}
	if differs != "" {
		return &tagError{ErrVerify, differs}
	}
	lost, err := audio.LostRole(from, half, tags)
	if err != nil {
		return err
	}
	if lost != "" {
		return &tagError{ErrPeople, lost}
	}
	return nil
}

// imageCount is the number of pictures embedded in a file.
func imageCount(path string) (int, error) {
	props, err := taglib.ReadProperties(path)
	return len(props.Images), err
}

// dropImages removes every embedded picture: TagLib clears one index per
// call, so it clears the first until none is left.
func dropImages(path string) error {
	for range maxImages {
		count, err := imageCount(path)
		if err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if err := taglib.WriteImage(path, nil); err != nil {
			return err
		}
	}

	// The last call may have removed the last one.
	count, err := imageCount(path)
	if err != nil {
		return err
	}
	if count != 0 {
		return errImages
	}
	return nil
}

// writeNew writes the content to a temporary file and renames it to to.
func writeNew(to, content string) error {
	if err := os.MkdirAll(filepath.Dir(to), dirMode); err != nil {
		return err
	}
	half := temp(to)
	if err := os.WriteFile(half, []byte(content), fileMode); err != nil {
		return err
	}
	if err := syncFile(half); err != nil {
		return err
	}
	return rename(half, to)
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

func (w *Writer) move(step model.Step, from, to string) error {
	if err := w.foldersFor(step, from, to); err != nil {
		return err
	}
	err := w.rename(from, to)
	if errors.Is(err, unix.EXDEV) {
		err = w.carry(step, from, to)
	}
	if err != nil {
		return err
	}
	return w.prune(step.From.Root, filepath.Dir(from))
}

// prune removes the folders that became empty, up to the root. A link to a
// folder stays; so does a lane of the inbox (auto, preview, bootleg): the
// watch does not see one made again. So does one the disk does not let go: the
// files are where they belong, and an empty folder harms nobody.
func (w *Writer) prune(root model.Root, dir string) error {
	for dir != w.folders[root] {
		if root == model.RootInbox && w.isLane(dir) {
			return nil
		}
		// Asked first: where Kontor may not write in the folder above, rmdir
		// says "permission denied" of a full one too.
		if full(dir) {
			return nil
		}
		err := w.rmdir(dir)
		if held(err) {
			slog.Warn("an empty folder stays, it cannot be removed", "folder", dir, "err", err)
			return nil
		}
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

// full says whether something is in a folder; false also if nobody can tell.
func full(dir string) bool {
	folder, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer folder.Close()
	names, _ := folder.Readdirnames(1)
	return len(names) > 0
}

// held says whether the disk keeps an empty folder: Kontor may not write in the
// one above, or it is a mount point.
func held(err error) bool {
	return errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EBUSY) || errors.Is(err, unix.EROFS)
}

func (w *Writer) isLane(dir string) bool {
	return filepath.Dir(dir) == w.folders[model.RootInbox] ||
		slices.ContainsFunc(w.lanes, func(lane string) bool { return strings.EqualFold(lane, dir) })
}

// rename never replaces a file. Network file systems lack the flag for it;
// there a check must do, Kontor is the only writer.
func rename(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		there, checkErr := files.Exists(to)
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

// temp is the name a file has until it is whole: ".kontor-01.flac", or for a
// long one ".kontor-long-5e….flac", with a hash of the name. TagLib needs the
// extension.
func temp(path string) string {
	dir, name := filepath.Split(path)
	if len(name) <= longestPlain {
		return filepath.Join(dir, model.OwnPrefix+name)
	}
	ext := filepath.Ext(name)
	if len(ext) > longestExt {
		ext = ""
	}
	return filepath.Join(dir, longPrefix+shortHash(name)+ext)
}

// shortHash stands for a text in a file name.
func shortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:hashLength])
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
