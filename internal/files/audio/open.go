package audio

import (
	"fmt"
	"os"
	"syscall"
)

// open opens an ordinary file only, without waiting: a pipe would be waited for
// without end. A copy of files.Open: by internal/arch no block both may use is
// for files.
func open(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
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
