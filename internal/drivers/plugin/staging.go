package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ErrOdd means a plugin left something that is no plain file.
var ErrOdd = errors.New("the plugin left something that is no plain file")

// Staging is where plugins put what they fetch, outside inbox, library and
// trash. A download has up to three folders:
//
//	12-new  what a plugin loads now
//	12      what was loaded and is kept, for the inbox or the owner
//	12-old  what was kept before, while the new takes its place
type Staging struct{ dir string }

// NewStaging returns the staging folder dir, an absolute path; it is made
// with the first download.
func NewStaging(dir string) Staging { return Staging{dir: dir} }

// Name is the folder of what is kept of a download, below the staging folder.
func (s Staging) Name(id int64) string { return strconv.FormatInt(id, 10) }

// Fresh is the folder a plugin loads a download into.
func (s Staging) Fresh(id int64) string { return s.Name(id) + "-new" }

// Make empties the fresh folder of a download and returns its path. What is
// kept stays.
func (s Staging) Make(id int64) (string, error) {
	if err := s.DropFresh(id); err != nil {
		return "", err
	}
	dir := filepath.Join(s.dir, s.Fresh(id))
	return dir, os.MkdirAll(dir, 0o700)
}

// Last is the highest number a folder of a download has, 0 without any.
func (s Staging) Last() (last int64, err error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
		return 0, nil // the download itself tells what is wrong
	}
	for _, entry := range entries {
		number, _, _ := strings.Cut(entry.Name(), "-") // e.g. 12-new
		if id, err := strconv.ParseInt(number, 10, 64); err == nil {
			last = max(last, id)
		}
	}
	return last, err
}

func (s Staging) old(id int64) string { return filepath.Join(s.dir, s.Name(id)+"-old") }

// Keep puts what was just loaded in place of what was kept. A crash leaves
// one of both, see Mend.
func (s Staging) Keep(id int64) error {
	kept := filepath.Join(s.dir, s.Name(id))
	if err := os.Rename(kept, s.old(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(filepath.Join(s.dir, s.Fresh(id)), kept); err != nil {
		return err
	}
	return os.RemoveAll(s.old(id))
}

// Mend ends a Keep that a crash cut short.
func (s Staging) Mend(id int64) error {
	kept := filepath.Join(s.dir, s.Name(id))
	if _, err := os.Lstat(kept); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(s.old(id), kept); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.RemoveAll(s.old(id))
}

// DropFresh removes what was just loaded.
func (s Staging) DropFresh(id int64) error {
	return os.RemoveAll(filepath.Join(s.dir, s.Fresh(id)))
}

// Drop removes all of a download.
func (s Staging) Drop(id int64) error {
	return errors.Join(s.DropFresh(id), os.RemoveAll(s.old(id)), os.RemoveAll(filepath.Join(s.dir, s.Name(id))))
}

// Plain makes sure a folder of a download holds plain files and folders
// alone: a link could bring a file of Kontor's own into the inbox.
func (s Staging) Plain(name string) error {
	root := filepath.Join(s.dir, name)
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("%w: %s", ErrOdd, filepath.Base(path))
		}
		return nil
	})
}

// Open opens a file in a folder of a download, e.g. "CD1/01.flac". It never
// leaves the folder, not even by a link that came after Plain: a process the plugin
// left running may still write there.
func (s Staging) Open(name, rel string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	defer root.Close()

	// Not blocking: a pipe would wait for a writer.
	file, err := root.OpenFile(rel, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.Join(err, fmt.Errorf("%w: %s", ErrOdd, rel))
	}
	return file, nil
}
