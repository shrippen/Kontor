package scan

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// The description of a book comes in the encoding its maker had.
func TestText(t *testing.T) {
	folders := files.Folders{model.RootLibrary: t.TempDir()}
	place := model.Place{Root: model.RootLibrary, Rel: "desc.txt"}
	for name, c := range map[string]struct{ content, want string }{
		"utf-8":        {"Müller – Nebel\n", "Müller – Nebel"},
		"utf-8, mark":  {"\xef\xbb\xbfNebel", "Nebel"},
		"iso-8859-1":   {"M\xfcller\r\n\r\nNebel\r\n", "Müller\n\nNebel"},
		"windows-1252": {"\x84Nebel\x93 \x96 1 \x80", "„Nebel“ – 1 €"},
		"utf-16":       {"\xff\xfeN\x00\xfc\x00", "Nü"},
		"empty":        {"", ""},
	} {
		if err := os.WriteFile(filepath.Join(folders[model.RootLibrary], place.Rel), []byte(c.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Text(folders, place); err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
	if _, err := Text(folders, model.Place{Root: model.RootLibrary, Rel: "none.txt"}); err == nil {
		t.Error("read a file that is not there")
	}
}
