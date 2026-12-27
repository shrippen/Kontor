package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The second folder of copies is none of those with music, nor the first one.
func TestDatabaseCopy(t *testing.T) {
	base, config := t.TempDir(), t.TempDir()
	for _, name := range []string{"in", "lib", "trash", "books", "books-trash"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "lib"), filepath.Join(base, "to-lib")); err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll("inbox: B/in\nlibrary: B/lib\ntrash: B/trash\nlibraries: [{name: books, kind: audiobook, library: B/books, trash: B/books-trash}]\ndatabase_copy: ", "B", base)

	for path, good := range map[string]bool{
		base + "/copies": true, config + "/second": true, base: true,
		"copies": false, config + "/backups": false, config + "/backups/": false, base + "/in": false,
		base + "/lib/x": false, base + "/to-lib/x": false, base + "/trash": false, base + "/books/x": false, base + "/books-trash": false,
	} {
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(text+path+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(config); (err == nil) != good {
			t.Errorf("%s: %v", path, err)
		}
	}
}
