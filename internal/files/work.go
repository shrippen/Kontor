package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"kontor/internal/model"
)

// JoinedBook is the name of an m4b in its folder of RootWork. It is there only
// once it is whole.
const JoinedBook = "book.m4b"

// workName is a folder of RootWork that Kontor made; any other is left alone.
var workName = regexp.MustCompile(`^[0-9a-f]{32}$`)

// NewWork makes an empty folder in RootWork; what lay in it goes.
func (f Folders) NewWork(name string) error {
	root := f[model.RootWork]
	if root == "" || !workName.MatchString(name) {
		return fmt.Errorf("%w: %s", ErrOutside, model.Place{Root: model.RootWork, Rel: name})
	}
	dir := filepath.Join(root, name)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o700)
}

// TidyWork removes the folders of RootWork without a whole book and those keep
// does not want; beside a book it removes what broke off while it was made.
func (f Folders) TidyWork(keep func(name string) bool) error {
	root := f[model.RootWork]
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var errs []error
	for _, entry := range entries {
		// A link is no folder here, so nothing outside is reached.
		if !entry.IsDir() || !workName.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		whole, err := Exists(filepath.Join(dir, JoinedBook))
		switch {
		case err != nil:
		case !whole || !keep(entry.Name()):
			err = os.RemoveAll(dir)
		default:
			err = onlyBook(dir)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// onlyBook leaves nothing but the book in its folder.
func onlyBook(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == JoinedBook {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}
