package model

import "golang.org/x/text/unicode/norm"

// FolderForm is a folder written one way: "ö" may come as one character or as
// two, as macOS writes it, and looks and means the same.
func FolderForm(folder string) string { return norm.NFC.String(folder) }

// SameFolder says whether two paths name the same folder.
func SameFolder(a, b string) bool { return FolderForm(a) == FolderForm(b) }
