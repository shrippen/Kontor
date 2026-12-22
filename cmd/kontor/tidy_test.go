package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const (
	tidyAlbum = "Old Artist/[1999] old album"
	tidyTrack = "01.01 - old title 1.flac"
)

// tidyFolders is an inbox album of flac tracks, each with two embedded
// pictures and a comment; withCover keeps its cover.jpg.
func tidyFolders(t *testing.T, tidy string, withCover bool) files.Folders {
	t.Helper()
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	dir := filepath.Join(folders[model.RootInbox], "new album")
	for i := 1; i <= 2; i++ {
		testkit.Pictures(t, filepath.Join(dir, fmt.Sprintf("track %d.flac", i)), 2)
	}
	if !withCover {
		if err := os.Remove(filepath.Join(dir, "cover.jpg")); err != nil {
			t.Fatal(err)
		}
	}

	config(t, folders, false)
	if tidy == "" {
		return folders
	}
	file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte(tidy+"\n"), text...), 0o600); err != nil {
		t.Fatal(err)
	}
	return folders
}

// picturesAndComment reads a flac file.
func picturesAndComment(t *testing.T, path string) (pictures int, comment []string) {
	t.Helper()
	props, err := taglib.ReadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := taglib.ReadTags(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(props.Images), tags["COMMENT"]
}

// With a cover file the copies lose comment and pictures, the source and
// the other tags keep theirs, undo restores the tree (E-18).
func TestImportTidies(t *testing.T) {
	folders := tidyFolders(t, "", true)
	inbox := testkit.Tree(t, folders[model.RootInbox])
	library := testkit.Tree(t, folders[model.RootLibrary])

	preview := kontor(t, "preview", "new album")
	if want := "- embedded pictures"; !strings.Contains(preview, want) || !strings.Contains(preview, "- COMMENT") {
		t.Errorf("preview lacks the clean-up:\n%s", preview)
	}

	kontor(t, "apply", "1")
	to := filepath.Join(folders[model.RootLibrary], tidyAlbum, tidyTrack)
	if pictures, comment := picturesAndComment(t, to); pictures != 0 || comment != nil {
		t.Errorf("copy: %d pictures, comment %v", pictures, comment)
	}
	if tags, err := taglib.ReadTags(to); err != nil || tags["TITLE"] == nil || tags["DATE"] == nil {
		t.Errorf("other tags: %v %v", tags, err)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], tidyAlbum, "cover.jpg")); err != nil {
		t.Error(err)
	}
	leftIn(t, inbox, testkit.Tree(t, folders[model.RootInbox]))
	moved, err := filepath.Glob(filepath.Join(folders[model.RootTrash], "*-inbox", "new album", "track 1.flac"))
	if err != nil || len(moved) != 1 {
		t.Fatalf("original in the trash: %v %v", moved, err)
	}
	if pictures, comment := picturesAndComment(t, moved[0]); pictures != 2 || comment == nil {
		t.Errorf("original: %d pictures, comment %v", pictures, comment)
	}

	kontor(t, "undo", "1")
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
	if got := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(got, inbox) {
		t.Errorf("inbox differs after undo: %v", got)
	}
}

// Without a cover file the album keeps its embedded pictures; the comment
// goes all the same.
func TestImportTidyKeepsOnlyCover(t *testing.T) {
	folders := tidyFolders(t, "", false)
	kontor(t, "preview", "new album")
	kontor(t, "apply", "1")

	to := filepath.Join(folders[model.RootLibrary], tidyAlbum, tidyTrack)
	if pictures, comment := picturesAndComment(t, to); pictures != 2 || comment != nil {
		t.Errorf("copy: %d pictures, comment %v", pictures, comment)
	}
}

// With tidy off everything is as before.
func TestImportTidyOff(t *testing.T) {
	folders := tidyFolders(t, "tidy: false", true)
	preview := kontor(t, "preview", "new album")
	if strings.Contains(preview, "embedded pictures") {
		t.Errorf("preview:\n%s", preview)
	}

	kontor(t, "apply", "1")
	to := filepath.Join(folders[model.RootLibrary], tidyAlbum, tidyTrack)
	// The comment may go by the owner's own rules (tags: remove).
	if pictures, _ := picturesAndComment(t, to); pictures != 2 {
		t.Errorf("copy: %d pictures", pictures)
	}
}

// The setting is on without a line in kontor.yaml.
func TestTidyDefault(t *testing.T) {
	config(t, testkit.Folders(t), true)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if !a.set.Tidy {
		t.Error("tidy is off by default")
	}
}

// A bootleg keeps its tags and its pictures (E-03).
func TestBootlegNotTidied(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 1)
	testkit.Pictures(t, filepath.Join(folders[model.RootInbox], "bootleg/Live/track 1.flac"), 2)
	config(t, folders, false)

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	found, err := a.inbox.Preview(context.Background(), "bootleg/Live", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range found.Change.Steps {
		if _, cleared := step.After["COMMENT"]; cleared || step.Images != model.ImagesKeep {
			t.Errorf("step touched: %+v", step)
		}
	}
}

// Tags the owner's rules never touch or only fill stay as they are, tidy
// or not: the rules win.
func TestTidyObeysTagRules(t *testing.T) {
	for _, rule := range []struct{ from, to string }{
		{"ignore: [GENRES]", "ignore: [GENRES, COMMENT]"},
		{"keep: [GENRE]", "keep: [GENRE, COMMENT]"},
	} {
		folders := tidyFolders(t, "", true)
		file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(string(text), "remove: [COMMENT]", "remove: []", 1)
		edited = strings.Replace(edited, rule.from, rule.to, 1)
		if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}

		kontor(t, "preview", "new album")
		kontor(t, "apply", "1")
		to := filepath.Join(folders[model.RootLibrary], tidyAlbum, tidyTrack)
		pictures, comment := picturesAndComment(t, to)
		if comment == nil {
			t.Errorf("%s: the comment is gone", rule.to)
		}
		if pictures != 0 {
			t.Errorf("%s: %d pictures left", rule.to, pictures)
		}
	}
}
