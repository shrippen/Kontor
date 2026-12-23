package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// bookBeside is a planned book of a library whose trash lies beside the
// music, as in kontor.example.yaml, while its books and the inbox are on
// other disks.
func bookBeside(t *testing.T) (disk, original string) {
	t.Helper()
	folders := testkit.Folders(t)
	disk = filepath.Join(t.TempDir(), "disk")
	folders[model.RootLibrary], folders[model.RootTrash] = filepath.Join(disk, "Music"), filepath.Join(disk, "trash")
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/Album/1.flac"), nil)
	config(t, folders, false)
	books := addBooks(t, folders)
	settingsText(t, func(old string) string {
		return strings.Replace(old, books[model.RootTrash], filepath.Join(disk, "trash-books"), 1)
	})
	kontor(t, "adopt", booksName)

	original = filepath.Join(folders[model.RootInbox], "auto/books/Fog/Fog.m4b")
	testkit.Audio(t, original, nil)
	place, sum := model.Place{Root: model.RootInbox, Rel: "auto/books/Fog/Fog.m4b"}, model.ContentSum(string(readFile(t, original)))
	planned, err := plan.Book(model.Book{Title: "Fog"}, plan.BookFiles{Track: model.Track{Place: place}, Sum: sum, Path: "Ann/Fog/Fog.m4b",
		Folder: "auto/books/Fog", Held: []plan.Held{{Name: "Fog.m4b", Sum: sum}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if _, err := a.libraries[booksName].Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return disk, original
}

// The disk of the music is not mounted: only its empty mount point is there.
// A book must not move its originals into it, also not after the music has
// made its trash there.
func TestBookWithoutMusicDisk(t *testing.T) {
	disk, original := bookBeside(t)
	if err := errors.Join(os.Rename(disk, disk+"-away"), os.Mkdir(disk, 0o755)); err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		if err := run(context.Background(), []string{"apply", "1"}, &bytes.Buffer{}); !errors.Is(err, change.ErrLibrary) {
			t.Errorf("%s: %v", when, err)
		}
		if !exists(original) || exists(filepath.Join(disk, "trash-books")) {
			t.Errorf("%s: the book or its trash went to the mount point", when)
		}
	}
	refused("empty")
	if exists(filepath.Join(disk, "trash")) {
		t.Error("the trash of the music was made in the mount point")
	}

	if err := errors.Join(os.Mkdir(filepath.Join(disk, "trash"), 0o755), os.Mkdir(filepath.Join(disk, "Music"), 0o755)); err != nil {
		t.Fatal(err)
	}
	refused("with a trash and an empty library")

	if err := errors.Join(os.RemoveAll(disk), os.Rename(disk+"-away", disk)); err != nil {
		t.Fatal(err)
	}
	kontor(t, "apply", "1")
	if exists(original) {
		t.Error("back, but the book did not come in")
	}
}

// With the music there, the first book makes the folders for what goes.
func TestBookMakesTrash(t *testing.T) {
	disk, original := bookBeside(t)
	for _, trash := range []string{"trash", "trash-books"} {
		if err := os.RemoveAll(filepath.Join(disk, trash)); err != nil {
			t.Fatal(err)
		}
	}
	kontor(t, "apply", "1")
	if exists(original) || !exists(filepath.Join(disk, "trash-books")) {
		t.Error("the book did not come in")
	}
}
