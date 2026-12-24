package scan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// The description of a book comes in the encoding its maker had.
func TestText(t *testing.T) {
	folders := files.Folders{model.RootLibrary: t.TempDir()}
	place := model.Place{Root: model.RootLibrary, Rel: "desc.txt"}
	for name, c := range map[string]struct {
		content, want string
		form          TextForm
	}{
		"utf-8":              {"Müller – Nebel\n", "Müller – Nebel", TextUTF8},
		"utf-8, mark":        {"\xef\xbb\xbfNebel", "Nebel", TextUTF8},
		"iso-8859-1":         {"M\xfcller\r\n\r\nNebel\r\n", "Müller\n\nNebel", TextOther},
		"windows-1252":       {"\x84Nebel\x93 \x96 1 \x80", "„Nebel“ – 1 €", TextOther},
		"utf-16":             {"\xff\xfeN\x00\xfc\x00", "Nü", TextOther},
		"utf-16, no mark":    {"N\x00e\x00b\x00", "Neb", TextOther},
		"utf-16be, no mark":  {"\x00N\x00\xfc", "Nü", TextOther},
		"cut in a letter":    {"a" + strings.Repeat("ü", maxText/2), "a" + strings.Repeat("ü", maxText/2-1), TextUTF8},
		"windows-1252, long": {strings.Repeat("\xfc", maxText+1), strings.Repeat("ü", maxText), TextOther},
		"empty":              {"", "", TextUTF8},
	} {
		if err := os.WriteFile(filepath.Join(folders[model.RootLibrary], place.Rel), []byte(c.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, form, err := Text(folders, place); err != nil || got != c.want || form != c.form {
			t.Errorf("%s: %.20q (%d), %s, %v, want %.20q (%d), %s", name, got, len(got), form, err, c.want, len(c.want), c.form)
		}
	}
	if _, _, err := Text(folders, model.Place{Root: model.RootLibrary, Rel: "none.txt"}); err == nil {
		t.Error("read a file that is not there")
	}
}
