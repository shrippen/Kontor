package files

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// ErrOdd is a link, a pipe or the like: it cannot be read like a file, or not
// be moved like one.
var ErrOdd = errors.New("a link, or neither a file nor a folder")

// Open opens an ordinary file, also behind a link, to read it. Anything else
// is ErrOdd: a pipe would be waited for without end. So the open does not wait,
// and what was opened is looked at, not the name: that may change meanwhile.
// files/audio has a copy: by internal/arch no block both may use is for files.
//
// A write lease, as a file server on this machine takes one, fails the open that
// does not wait. An ordinary file is then opened again and waits for the holder;
// a pipe put there between the look at the name and that open is waited for.
func Open(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		if err = Ordinary(path); err == nil {
			file, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NOCTTY, 0)
		}
	}
	// What a socket, or a device without its hardware, answers.
	if errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ENODEV) {
		return nil, &fs.PathError{Op: "open", Path: path, Err: ErrOdd}
	}
	if err != nil {
		return nil, err
	}

	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "open", Path: path, Err: ErrOdd}
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// ReadFile is os.ReadFile that reads an ordinary file only (see Open).
func ReadFile(path string) ([]byte, error) {
	file, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// Ordinary is ErrOdd if path is no ordinary file, for a library that opens it
// by its name (TagLib). It cannot hold that name: who puts a pipe there just
// now is not seen.
func Ordinary(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &fs.PathError{Op: "open", Path: path, Err: ErrOdd}
	}
	return nil
}

// Special says whether a mode is that of a pipe, a socket or a device.
func Special(mode fs.FileMode) bool {
	return mode&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice|fs.ModeIrregular) != 0
}
