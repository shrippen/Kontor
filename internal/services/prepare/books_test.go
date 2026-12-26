package prepare

import (
	"path/filepath"
	"testing"
)

// A folder for audiobooks, and one that holds it, is touched also as macOS
// writes its name, each umlaut as two signs.
func TestUmlautBooksTouched(t *testing.T) {
	const typed, mac = "auto/H\u00f6rb\u00fccher", "auto/Ho\u0308rbu\u0308cher"
	rules := Rules{Books: []string{typed}}
	for _, folder := range []string{mac, mac + "/Fog", "auto"} {
		if !rules.touchBooks(folder) {
			t.Errorf("%+q holds no books", folder)
		}
	}
}

// The music leaves alone what the audiobooks take as their own.
func TestBooksOfOtherLetters(t *testing.T) {
	for books, folder := range map[string]string{
		"auto/t\u0308x":                       "auto/T\u0308x/Fog",
		"auto/\u03bb\u03bf\u03b3\u03bf\u03c2": "auto/\u039b\u039f\u0393\u039f\u03a3/Fog",
		"auto/\u0130x":                        "auto/ix",
	} {
		if !(Rules{Books: []string{books}}).ForBooks(folder) {
			t.Errorf("%+q is music beside %+q", folder, books)
		}
	}
}

// Without libraries no folder is one for audiobooks.
func TestNoBooks(t *testing.T) {
	if (Rules{}).touchBooks("auto") || (Rules{}).ForBooks(filepath.Join("auto", "Audiobooks")) {
		t.Error("books without a library")
	}
}
