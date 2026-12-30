// Package files knows the folders Kontor works in. Reading is in scan,
// writing in apply; the work folder, which holds no originals, is in work.go.
package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// ErrOutside means a path leaves the folders Kontor may touch.
var ErrOutside = errors.New("path outside the configured folders")

// errLinkOut is the one the owner made: a folder that is a link to elsewhere.
var errLinkOut = fmt.Errorf("%w by a link", ErrOutside)

// Folders maps each root to its absolute path.
type Folders map[model.Root]string

// Abs returns the real path of a place. It refuses "../x" and a link that
// leads out of the root. RootWork may be missing: what is not there is just not
// there.
func (f Folders) Abs(place model.Place) (string, error) {
	root, ok := f[place.Root]
	if !ok || !filepath.IsLocal(place.Rel) {
		return "", fmt.Errorf("%w: %s", ErrOutside, place)
	}

	abs := filepath.Join(root, place.Rel)
	err := inside(root, abs)
	if place.Root == model.RootWork && errors.Is(err, fs.ErrNotExist) {
		return abs, nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, place)
	}
	return abs, nil
}

// inside follows the links of the part of the path that exists already.
func inside(root, abs string) error {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}

	for dir := abs; len(dir) >= len(root); dir = filepath.Dir(dir) {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if resolved != realRoot && !strings.HasPrefix(resolved, realRoot+string(filepath.Separator)) {
			return errLinkOut
		}
		return nil
	}
	return nil
}

// Exists tells whether there is a file or folder at abs; a link counts as
// itself, not as what it points to.
func Exists(abs string) (bool, error) {
	_, err := os.Lstat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
