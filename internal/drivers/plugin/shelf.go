package plugin

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Shelf is the folder of the plugins, as far as packages are put into it. Both
// work folders lie in it, so that each move is one rename; Find sees no plugin
// in them, as theirs lie one folder deeper.
//
//	package ─► .new/<name> ─► <name> ─► .old/<name>
//	                             └─ data/ goes along
//
// What goes for good is first moved to .gone: removing it takes long.
type Shelf struct{ dir string }

const (
	newFolder  = ".new"
	oldFolder  = ".old"
	goneFolder = ".gone"
	// swapMark, after the name of a plugin in .old, says that its swap is under
	// way; no plugin may be named so.
	swapMark = ".swap"

	maxEntries  = 50_000 // the folders they need included
	maxDepth    = 64
	maxUnpacked = 2 << 30

	folderMode  = 0o755
	programMode = 0o755
	fileMode    = 0o644
	anyExec     = 0o111
)

var (
	// ErrPackage means a package holds what none may, or cannot be read.
	ErrPackage = errors.New("the package is damaged or holds what none may")
	// ErrNoneBefore means there is no version to go back to.
	ErrNoneBefore = errors.New("there is no version before")

	// ErrStuck means a swap failed and could not be taken back: Repair goes on.
	ErrStuck = errors.New("a swap of this plugin stuck halfway")

	packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

// PackageName tells whether a package may have this name; it becomes a folder.
func PackageName(name string) bool { return packageName.MatchString(name) }

// NewShelf returns that of the plugin folder.
func NewShelf(dir string) (Shelf, error) {
	abs, err := filepath.Abs(dir)
	return Shelf{dir: abs}, err
}

func (s Shelf) place(name string) string { return filepath.Join(s.dir, name) }
func (s Shelf) fresh(name string) string { return filepath.Join(s.dir, newFolder, name) }
func (s Shelf) past(name string) string  { return filepath.Join(s.dir, oldFolder, name) }

// Unpack puts a package beside the plugin of that name and returns it, ready to
// describe itself. Nothing of it was run.
func (s Shelf) Unpack(name string, from io.Reader) (Plugin, error) {
	if !PackageName(name) {
		return Plugin{}, fmt.Errorf("%w: the name %q", ErrPackage, name)
	}
	if err := s.Discard(name); err != nil {
		return Plugin{}, err
	}
	dir := s.fresh(name)
	if err := os.MkdirAll(dir, folderMode); err != nil {
		return Plugin{}, err
	}
	if err := unpack(from, dir); err != nil {
		return Plugin{}, err
	}
	out, err := read(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, fmt.Errorf("%w: no %s", ErrPackage, manifest)
	}
	if errors.Is(err, errManifest) {
		return out, fmt.Errorf("%w: %w", ErrPackage, err)
	}
	return out, err
}

// Discard removes what was unpacked and not put in place. After a swap that
// stuck halfway data/ may lie there: then only Repair may.
func (s Shelf) Discard(name string) error {
	if there(s.mark(name)) {
		return ErrStuck
	}
	return os.RemoveAll(s.fresh(name))
}

// Put puts the unpacked plugin in the place of the one that is there, which is
// kept. Nobody may use either. If it fails, all is as before.
func (s Shelf) Put(name string) error { return s.swap(name, s.fresh(name), s.past(name)) }

// Back puts the version before in place again, and keeps the one that was. A
// plugin the owner removed stays away.
func (s Shelf) Back(name string) error {
	if there(s.mark(name)) {
		return ErrStuck
	}
	if !s.HasBefore(name) || !there(s.place(name)) {
		return ErrNoneBefore
	}
	if err := s.swap(name, s.past(name), s.fresh(name)); err != nil {
		return err
	}
	return os.Rename(s.fresh(name), s.past(name))
}

// HasBefore tells whether there is a version to go back to.
func (s Shelf) HasBefore(name string) bool {
	return PackageName(name) && there(filepath.Join(s.past(name), manifest))
}

func (s Shelf) swap(name, from, out string) error {
	if there(s.mark(name)) {
		return ErrStuck
	}
	// What a describe left there; the real one is in the plugin in use.
	if err := os.RemoveAll(filepath.Join(from, dataFolder)); err != nil {
		return err
	}
	place := s.place(name)
	if !there(place) {
		return os.Rename(from, place)
	}

	for _, folder := range []string{filepath.Dir(out), filepath.Dir(s.mark(name))} {
		if err := os.MkdirAll(folder, folderMode); err != nil {
			return err
		}
	}
	if err := os.WriteFile(s.mark(name), nil, fileMode); err != nil {
		return err
	}
	aside, err := s.putAside(out)
	if err != nil {
		return errors.Join(err, os.Remove(s.mark(name)))
	}
	err = exchange(place, from, out)
	if errors.Is(err, ErrStuck) {
		return err // the mark has Repair go on
	}
	if err != nil && aside != "" {
		err = errors.Join(err, os.Rename(aside, out))
	}
	return errors.Join(err, os.Remove(s.mark(name)))
}

func (s Shelf) mark(name string) string { return s.past(name) + swapMark }

// exchange moves place to out and from to place, with data/ staying at place.
// If it fails, all is as before, or it is ErrStuck.
func exchange(place, from, out string) error {
	if err := os.Rename(place, out); err != nil {
		return err
	}
	err := moveData(out, from)
	if err == nil {
		err = os.Rename(from, place)
	}
	if err == nil {
		return nil
	}
	var back error
	if there(filepath.Join(from, dataFolder)) {
		back = moveData(from, out)
	}
	if back == nil {
		back = os.Rename(out, place)
	}
	if back != nil {
		return fmt.Errorf("%w: %w, then %w", ErrStuck, err, back)
	}
	return err
}

// putAside moves a folder, if it is there, to where Sweep removes it, and
// returns where that is.
func (s Shelf) putAside(path string) (string, error) {
	if !there(path) {
		return "", nil
	}
	gone := filepath.Join(s.dir, goneFolder)
	if err := os.MkdirAll(gone, folderMode); err != nil {
		return "", err
	}
	room, err := os.MkdirTemp(gone, "")
	if err != nil {
		return "", err
	}
	aside := filepath.Join(room, "plugin")
	return aside, os.Rename(path, aside)
}

// Sweep removes what was put aside. Plugins may work meanwhile.
func (s Shelf) Sweep() error { return os.RemoveAll(filepath.Join(s.dir, goneFolder)) }

// moveData hands data/ on, if there is one.
func moveData(from, to string) error {
	err := os.Rename(filepath.Join(from, dataFolder), filepath.Join(to, dataFolder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Repair ends a swap that was killed, and removes what was only unpacked. Call
// it before the plugins are used.
func (s Shelf) Repair() error {
	var errs []error
	kept, err := os.ReadDir(filepath.Join(s.dir, oldFolder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, entry := range kept {
		name, swapping := strings.CutSuffix(entry.Name(), swapMark)
		if !swapping {
			continue // a plugin that is gone was removed by the owner
		}
		errs = append(errs, s.mend(name))
	}
	if err := errors.Join(errs...); err != nil {
		return err // data/ may still lie in .new
	}
	return errors.Join(os.RemoveAll(filepath.Join(s.dir, newFolder)), s.Sweep())
}

// mend ends the swap of one plugin. data/ comes to where the plugin is; while
// it does not, all stays, the mark too.
func (s Shelf) mend(name string) error {
	place := s.place(name)
	if !there(filepath.Join(place, manifest)) && there(s.past(name)) {
		if err := s.restore(name); err != nil {
			return err
		}
	}
	for _, from := range []string{s.fresh(name), s.past(name)} {
		if !there(filepath.Join(from, dataFolder)) {
			continue
		}
		// Kontor may have made an empty one there; os.Remove takes no other.
		if err := os.Remove(filepath.Join(place, dataFolder)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s has another data/ by now: %w", ErrStuck, name, err)
		}
		if err := moveData(from, place); err != nil {
			return err
		}
	}
	return os.Remove(s.mark(name))
}

// restore puts the kept version in the empty place, with data/ from wherever
// the swap had it.
func (s Shelf) restore(name string) error {
	// Kontor may have made an empty data/ there. Anything else stays.
	for _, path := range []string{filepath.Join(s.place(name), dataFolder), s.place(name)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if past := s.past(name); !there(filepath.Join(past, dataFolder)) {
		if err := moveData(s.fresh(name), past); err != nil {
			return err
		}
	}
	return os.Rename(s.past(name), s.place(name))
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// unpack writes a tar.gz into the empty folder dir: files, folders and links
// that stay inside. os.Root keeps every path from leaving.
func unpack(from io.Reader, dir string) error {
	packed, err := gzip.NewReader(from)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPackage, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	var links []string
	in := tar.NewReader(packed)
	room := allowance{bytes: maxUnpacked, entries: maxEntries, folders: map[string]bool{".": true}}
	for {
		head, err := in.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrPackage, err)
		}
		name := path.Clean(head.Name)
		if err := room.take(name, head.Size); err != nil {
			return err
		}
		if head.Typeflag == tar.TypeSymlink {
			links = append(links, name)
		}
		if err := putEntry(root, head, in); err != nil {
			return err
		}
	}

	// Only now is all there that a link may lead to.
	for _, link := range links {
		if _, err := root.Stat(link); err != nil {
			return fmt.Errorf("%w: the link %q leads nowhere inside", ErrPackage, link)
		}
	}
	return nil
}

// allowance is what a package may still bring; folders are those it has.
type allowance struct {
	bytes   int64
	entries int
	folders map[string]bool
}

func (a *allowance) take(name string, size int64) error {
	if strings.Count(name, "/") > maxDepth {
		return fmt.Errorf("%w: too deep", ErrPackage)
	}
	a.entries--
	for above := path.Dir(name); !a.folders[above] && above != "/"; above = path.Dir(above) {
		a.folders[above] = true
		a.entries--
	}
	if a.bytes -= size; size < 0 || a.bytes < 0 || a.entries < 0 {
		return fmt.Errorf("%w: too much", ErrPackage)
	}
	return nil
}

func putEntry(root *os.Root, head *tar.Header, content io.Reader) error {
	name := path.Clean(head.Name)
	if head.Typeflag == tar.TypeXGlobalHeader || name == "." {
		return nil
	}
	top, _, _ := strings.Cut(name, "/")
	if !filepath.IsLocal(name) || top == dataFolder {
		return fmt.Errorf("%w: the path %q", ErrPackage, head.Name)
	}

	if err := root.MkdirAll(path.Dir(name), folderMode); err != nil {
		return refused(err)
	}
	switch head.Typeflag {
	case tar.TypeDir:
		return refused(root.MkdirAll(name, folderMode))
	case tar.TypeSymlink:
		if path.IsAbs(head.Linkname) {
			return fmt.Errorf("%w: the link %q", ErrPackage, head.Name)
		}
		return refused(root.Symlink(head.Linkname, name))
	case tar.TypeReg:
		return putFile(root, name, head, content)
	}
	return fmt.Errorf("%w: %q is neither file, folder nor link", ErrPackage, head.Name)
}

func putFile(root *os.Root, name string, head *tar.Header, content io.Reader) error {
	mode := fs.FileMode(fileMode)
	if head.Mode&anyExec != 0 {
		mode = programMode
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return refused(err)
	}
	_, err = io.Copy(file, packedReader{content})
	return errors.Join(err, file.Close())
}

// packedReader says of an error while reading that the package is to blame.
type packedReader struct{ from io.Reader }

func (r packedReader) Read(into []byte) (int, error) {
	n, err := r.from.Read(into)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w: %w", ErrPackage, err)
	}
	return n, err
}

// refused says of a path that cannot be that the package is to blame, not the
// disk: one that is there twice, or leads through a file or out of the folder.
func refused(err error) error {
	if err == nil || errors.Is(err, syscall.ENOSPC) || errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrPackage, err)
}
