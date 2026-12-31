package scan

import (
	"bytes"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"

	"kontor/internal/files"
	"kontor/internal/model"
)

// ReadPicture reads a picture file; nil for what is no ordinary file or over
// 20 MB.
func ReadPicture(folders files.Folders, place model.Place) ([]byte, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	data, err := pictureUpTo(abs, maxPicture)
	if errors.Is(err, files.ErrOdd) {
		return nil, nil
	}
	return data, err
}

// pictureUpTo reads a picture file; nil for one of more than limit bytes.
func pictureUpTo(abs string, limit int64) ([]byte, error) {
	if err := files.Ordinary(abs); err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || info.Size() > limit {
		return nil, err
	}
	return files.ReadFile(abs)
}

// Dimensions are the width and height a picture says it has.
func Dimensions(data []byte) (width, height int) {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return size.Width, size.Height
}

// Files names the files directly in a folder, not those of its subfolders;
// none for a folder that is not there.
func Files(folders files.Folders, place model.Place) ([]string, error) {
	dir, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Clean(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var out []string
	for _, entry := range entries {
		if !entry.IsDir() && !isTemp(entry) {
			out = append(out, entry.Name())
		}
	}
	return out, nil
}
