package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The originals lie apart from every folder Kontor works in, also through
// links. A folder that is not there yet is taken.
func TestBackup(t *testing.T) {
	base, config := t.TempDir(), t.TempDir()
	for _, dir := range []string{"in/sub", "lib", "trash", "books", "books-trash", "backup", "far"} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"to-lib": "lib", "to-base": ".", "to-sub": "in/sub"} {
		if err := os.Symlink(filepath.Join(base, target), filepath.Join(base, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "far"), filepath.Join(config, "work")); err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll("inbox: B/in\nlibrary: B/lib\ntrash: B/trash\nlibraries: [{name: books, kind: audiobook, library: B/books, trash: B/books-trash}]\nbackup: ", "B", base)

	check := func(backup string) error {
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(text+backup+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		set, err := Load(config)
		if err == nil && set.Backup != backup {
			t.Errorf("%s: %q", backup, set.Backup)
		}
		return err
	}
	for _, good := range []string{base + "/backup", base + "/not-mounted/backup", base + "/lib-old"} {
		if err := check(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for _, bad := range []string{
		"backup", "/", base, config, config + "/work/x",
		base + "/in", base + "/in/backup", base + "/lib", base + "/lib/backup", base + "/trash/x",
		base + "/books", base + "/books/x", base + "/books-trash",
		base + "/to-lib", base + "/to-lib/new", base + "/to-base", base + "/to-sub", base + "/far", base + "/far/x",
	} {
		if err := check(bad); err == nil {
			t.Errorf("%s: taken", bad)
		}
	}
}

// Originals and artist pictures lie apart: pictures written into backup would
// lie among the originals, and only pictures belong in artist_images (C-02).
func TestBackupArtistImages(t *testing.T) {
	base := t.TempDir()
	text := strings.ReplaceAll("inbox: B/in\nlibrary: B/lib\ntrash: B/trash\n", "B", base)

	for name, c := range map[string]struct{ backup, images string }{
		"the same folder":    {"faces", "faces"},
		"pictures in backup": {"backup", "backup/faces"},
		"backup in pictures": {"faces/backup", "faces"},
	} {
		folders := "backup: " + filepath.Join(base, c.backup) + "\nartist_images: " + filepath.Join(base, c.images) + "\n"
		if _, err := load(t, text+folders); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, err := load(t, text+"backup: "+base+"/backup\nartist_images: "+base+"/faces\n"); err != nil {
		t.Errorf("apart: %v", err)
	}
}
