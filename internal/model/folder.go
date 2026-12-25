package model

import (
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// FolderForm is a folder written one way: "ö" may come as one character or as
// two, as macOS writes it, and looks and means the same.
func FolderForm(folder string) string { return norm.NFC.String(folder) }

// SameFolder says whether two paths name the same folder.
func SameFolder(a, b string) bool { return FolderForm(a) == FolderForm(b) }

// AnyCaseForm is FolderForm for any case of letters. A name of the path that is
// not in UTF-8 stays as it is: ToLower would make all its odd bytes the same.
func AnyCaseForm(folder string) string {
	names := strings.Split(FolderForm(folder), "/")
	for i, name := range names {
		if utf8.ValidString(name) {
			names[i] = strings.ToLower(name)
		}
	}
	return strings.Join(names, "/")
}

// SameAnyCase is SameFolder for any case of letters: a file system may treat
// both as one folder. Names not in UTF-8 are the same only byte by byte.
func SameAnyCase(a, b string) bool {
	return slices.EqualFunc(strings.Split(a, "/"), strings.Split(b, "/"), func(x, y string) bool {
		if !utf8.ValidString(x) || !utf8.ValidString(y) {
			return x == y
		}
		return strings.EqualFold(FolderForm(x), FolderForm(y))
	})
}
