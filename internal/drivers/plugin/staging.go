package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// ErrOdd means a plugin left something that is no plain file.
var ErrOdd = errors.New("the plugin left something that is no plain file")

// Staging is where plugins put what they fetch: one folder per download,
// outside inbox, library and trash.
type Staging struct{ dir string }

// NewStaging returns the staging folder dir, an absolute path; it is made
// with the first download.
func NewStaging(dir string) Staging { return Staging{dir: dir} }

// Dir is the folder that holds the downloads.
func (s Staging) Dir() string { return s.dir }

// Name is the folder of a download below Dir.
func (s Staging) Name(id int64) string { return strconv.FormatInt(id, 10) }

// Make gives a download an empty folder; what an earlier try left there is
// removed.
func (s Staging) Make(id int64) (string, error) {
	if err := s.Drop(id); err != nil {
		return "", err
	}
	dir := filepath.Join(s.dir, s.Name(id))
	return dir, os.MkdirAll(dir, 0o700)
}

// Drop removes the folder of a download.
func (s Staging) Drop(id int64) error { return os.RemoveAll(filepath.Join(s.dir, s.Name(id))) }

// Plain makes sure a download holds plain files and folders alone: a link
// could bring a file of Kontor's own into the inbox.
func (s Staging) Plain(id int64) error {
	root := filepath.Join(s.dir, s.Name(id))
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

// Open opens a file of a download, e.g. "CD1/01.flac". It never leaves the
// download, not even by a link that came after Plain: a process the plugin
// left running may still write there.
func (s Staging) Open(id int64, rel string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Join(s.dir, s.Name(id)))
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
