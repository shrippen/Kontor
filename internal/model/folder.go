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

// Folded is a text as a search compares it: without case, and "Ä" the same
// whether it is one sign or A with two dots, as a Mac writes folders.
func Folded(text string) string { return strings.ToLower(norm.NFC.String(text)) }

// LiesBelow says whether folder lies below outer, at any depth; no folder lies
// below itself. It goes byte by byte. No relative path lies below "." or "": a
// caller that means the root says so. "" stands for "/" before absolute paths.
//
//	LiesBelow("Ann/Fog", "Ann") ─► true
//	LiesBelow("Ann", "Ann/Fog"), LiesBelow("Ann", "Ann"), LiesBelow("Anna", "Ann") ─► false
func LiesBelow(folder, outer string) bool { return strings.HasPrefix(folder, outer+"/") }

// SameFolder says whether two paths name the same folder.
func SameFolder(a, b string) bool { return FolderForm(a) == FolderForm(b) }

// SameAnyCase is SameFolder for any case of letters: a file system may treat
// both as one folder. A name of the path that is not in UTF-8 is taken as it is,
// the same only byte by byte.
func SameAnyCase(a, b string) bool {
	return slices.EqualFunc(strings.Split(a, "/"), strings.Split(b, "/"), sameLetters)
}

// sameLetters compares one name of a path in several ways, as none does all:
// only taken apart "λόγος" is "ΛΌΓΟΣ" with its accent as a sign of its own (two
// small letters for one capital), and only ToLower pairs "İ" with "i".
func sameLetters(x, y string) bool {
	if !utf8.ValidString(x) || !utf8.ValidString(y) {
		return x == y
	}
	//lint:ignore SA6005 EqualFold does not pair "İ" with "i"
	return strings.EqualFold(x, y) || strings.ToLower(x) == strings.ToLower(y) ||
		strings.EqualFold(norm.NFD.String(x), norm.NFD.String(y)) || lowered(x) == lowered(y)
}

// lowered is a name in small letters, put together again: of "İ" with an accent
// "i" and the accent are left, which are one sign.
func lowered(name string) string { return FolderForm(strings.ToLower(FolderForm(name))) }

// AnyCaseForm is a path as a key that is the same in any case of letters and
// Unicode form. A name not in UTF-8 stays as it is: ToLower would make all its
// odd bytes the same.
func AnyCaseForm(folder string) string {
	names := strings.Split(folder, "/")
	for i, name := range names {
		if utf8.ValidString(name) {
			names[i] = lowered(name)
		}
	}
	return strings.Join(names, "/")
}
