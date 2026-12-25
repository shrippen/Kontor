package inbox

import (
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
)

// errBooks means the folder is for audiobooks, which services/books takes in.
var errBooks = errors.New("this folder of the inbox is for audiobooks, not for music")

// forBooks says whether an inbox folder is one for audiobooks or lies in one,
// in any case of letters and Unicode form: a file system may treat both as one
// folder.
func (r Rules) forBooks(folder string) bool {
	folder = path.Clean(filepath.ToSlash(folder))
	return slices.ContainsFunc(r.Books, func(books string) bool { return within(folder, books) })
}

// touchBooks is forBooks also for a folder that holds one, such as "auto".
func (r Rules) touchBooks(folder string) bool {
	folder = path.Clean(filepath.ToSlash(folder))
	return r.forBooks(folder) || slices.ContainsFunc(r.Books, func(books string) bool { return folder == "." || within(books, folder) })
}

func within(folder, above string) bool {
	folder, above = model.AnyCaseForm(folder), model.AnyCaseForm(above)
	return folder == above || strings.HasPrefix(folder, above+"/")
}

// music leaves the folders for audiobooks out of what scan.List found.
func (r Rules) music(folders map[string][]model.File) map[string][]model.File {
	for folder := range folders {
		if r.forBooks(folder) {
			delete(folders, folder)
		}
	}
	return folders
}
