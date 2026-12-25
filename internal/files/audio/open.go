package audio

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// open opens an ordinary file only, without waiting: a pipe would be waited for
// without end. A copy of files.Open: by internal/arch no block both may use is
// for files.
//
// Under a write lease the open that does not wait fails: an ordinary file is then
// opened again and waits, also for a pipe put there just after the look.
func open(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		file, err = openLeased(path)
	}
	if err != nil {
		return nil, err
	}

	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s is not an ordinary file", path)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// openLeased waits for the holder of a lease on an ordinary file.
func openLeased(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not an ordinary file", path)
	}
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOCTTY, 0)
}
