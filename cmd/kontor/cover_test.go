package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// embed is a picture to put into a track, with the type it claims.
type embed struct {
	data       []byte
	kind, mime string
}

func picture(t *testing.T, shade uint8, format string) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 4, 4))
	img.SetGray(0, 0, color.Gray{Y: shade})
	var out bytes.Buffer
	err := png.Encode(&out, img)
	if format == "jpeg" {
		out.Reset()
		err = jpeg.Encode(&out, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// coverFolders is an inbox album of flac tracks without a cover file, each
// with the pictures given for it.
func coverFolders(t *testing.T, tracks ...[]embed) files.Folders {
	t.Helper()
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", len(tracks))
	dir := filepath.Join(folders[model.RootInbox], "new album")
	if err := os.Remove(filepath.Join(dir, "cover.jpg")); err != nil {
		t.Fatal(err)
	}
	for i, pictures := range tracks {
		path := filepath.Join(dir, fmt.Sprintf("track %d.flac", i+1))
		for n, p := range pictures {
			if err := taglib.WriteImageOptions(path, p.data, n, p.kind, "", p.mime); err != nil {
				t.Fatal(err)
			}
		}
	}
	config(t, folders, false)
	return folders
}

// embedded is the bytes of every picture of a track.
func embedded(t *testing.T, path string) [][]byte {
	t.Helper()
	props, err := taglib.ReadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for i := range props.Images {
		data, err := taglib.ReadImageOptions(path, i)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, data)
	}
	return out
}

// coverCase is an album and the cover an import takes out of it.
type coverCase struct {
	name   string
	tracks [][]embed
	file   string // the cover file, "" for none
	want   []byte // its bytes
	keeps  bool   // the copies keep their pictures
}

// checkPreview wants the preview to say what will happen.
func checkPreview(t *testing.T, preview string, c coverCase) {
	t.Helper()
	if got := strings.Contains(preview, "- embedded pictures"); got == c.keeps {
		t.Errorf("preview says removed %v:\n%s", got, preview)
	}
	if got := strings.Contains(preview, "stay in the tracks"); got != (c.keeps && c.file != "") {
		t.Errorf("preview says stay %v:\n%s", got, preview)
	}
	if c.file != "" && !strings.Contains(preview, "write library:"+tidyAlbum+"/"+c.file) {
		t.Errorf("preview lacks %s:\n%s", c.file, preview)
	}
}

// checkAlbum wants the cover file and the pictures left in the copies.
func checkAlbum(t *testing.T, album string, c coverCase) {
	t.Helper()
	covers := coversIn(t, album) // no Glob: "[1999]" is a pattern
	if c.file == "" && len(covers) != 0 {
		t.Errorf("covers %v", covers)
	}
	if c.file != "" {
		got, err := os.ReadFile(filepath.Join(album, c.file))
		if err != nil || !bytes.Equal(got, c.want) || len(covers) != 1 {
			t.Errorf("cover %v: %d bytes, %v", covers, len(got), err)
		}
	}
	for i, pictures := range c.tracks {
		to := filepath.Join(album, fmt.Sprintf("01.%02d - old title %d.flac", i+1, i+1))
		want := 0
		if c.keeps {
			want = len(pictures)
		}
		if got := embedded(t, to); len(got) != want {
			t.Errorf("track %d: %d pictures, want %d", i+1, len(got), want)
		}
	}
}

// The cover comes out of the tracks as a file with exactly its bytes (E-18);
// the copies lose it only if nothing else would be lost.
func TestEmbeddedCover(t *testing.T) {
	one, two := picture(t, 10, "png"), picture(t, 200, "png")
	jpg := picture(t, 90, "jpeg")
	front := func(data []byte) []embed { return []embed{{data, "Front Cover", ""}} }

	for _, c := range []coverCase{
		{"one in all", [][]embed{front(one), front(one)}, "cover.png", one, false},
		{"only on the second", [][]embed{nil, front(one)}, "cover.png", one, false},
		{"wrong type claimed", [][]embed{{{jpg, "Front Cover", "image/png"}}, front(jpg)}, "cover.jpg", jpg, false},
		{"not named front", [][]embed{{{one, "Other", ""}}, {{one, "Other", ""}}}, "cover.png", one, false},
		{"differing", [][]embed{front(one), front(two)}, "cover.png", one, true},
		{"two in a track", [][]embed{{{two, "Back Cover", ""}, {one, "Front Cover", ""}}, front(one)}, "cover.png", one, true},
		{"the same twice", [][]embed{{{one, "Front Cover", ""}, {one, "Back Cover", ""}}}, "cover.png", one, true},
		{"broken", [][]embed{front([]byte("\x89PNG\r\n\x1a\nbroken")), front(one)}, "", nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			folders := coverFolders(t, c.tracks...)
			inbox := testkit.Tree(t, folders[model.RootInbox])
			library := testkit.Tree(t, folders[model.RootLibrary])

			preview := kontor(t, "preview", "new album")
			if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
				t.Errorf("the preview changed the library: %v", got)
			}
			checkPreview(t, preview, c)

			kontor(t, "apply", "1")
			checkAlbum(t, filepath.Join(folders[model.RootLibrary], tidyAlbum), c)
			leftIn(t, inbox, testkit.Tree(t, folders[model.RootInbox]))

			kontor(t, "undo", "1")
			if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
				t.Errorf("library differs after undo: %v", got)
			}
			if got := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Errorf("inbox differs after undo: %v", got)
			}
		})
	}
}

// coversIn names the files of a folder called cover.*.
func coversIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "cover.") {
			out = append(out, entry.Name())
		}
	}
	return out
}

// Without tidy, and for a bootleg, no cover is taken out.
func TestEmbeddedCoverStaysIn(t *testing.T) {
	for _, c := range []struct{ name, folder, tidy string }{
		{"tidy off", "new album", "tidy: false\n"},
		{"bootleg", "bootleg/Live", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			folders := testkit.Folders(t)
			testkit.Album(t, folders, c.folder, ".flac", 1)
			dir := filepath.Join(folders[model.RootInbox], c.folder)
			testkit.Pictures(t, filepath.Join(dir, "track 1.flac"), 1)
			if err := os.Remove(filepath.Join(dir, "cover.jpg")); err != nil {
				t.Fatal(err)
			}
			config(t, folders, false)
			file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, append([]byte(c.tidy), text...), 0o600); err != nil {
				t.Fatal(err)
			}

			a, err := open()
			if err != nil {
				t.Fatal(err)
			}
			defer a.db.Close()
			found, err := a.inbox.Preview(context.Background(), c.folder, "", model.OriginOwner)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(found.Change.Steps, func(step model.Step) bool {
				return step.Kind == model.StepWrite || step.Images != model.ImagesKeep
			}) {
				t.Errorf("steps: %+v", found.Change.Steps)
			}
		})
	}
}

// A cover file counts only if it is a readable picture: an empty or broken
// one stays in the inbox, and the embedded picture is not removed for it.
func TestUnreadableCoverFile(t *testing.T) {
	one, jpg := picture(t, 10, "png"), picture(t, 90, "jpeg")
	huge := hugePicture(t)
	front := []embed{{one, "Front Cover", ""}}

	for _, c := range []struct {
		name   string
		files  map[string][]byte // in the inbox folder
		tracks []embed
		file   string   // the cover in the library, "" for none
		want   []byte   // its bytes
		kept   int      // pictures left in the copy
		stay   []string // files the preview leaves behind
	}{
		{"empty", map[string][]byte{"cover.jpg": nil}, front, "cover.png", one, 0, []string{"cover.jpg"}},
		{"cut short", map[string][]byte{"cover.jpg": jpg[:len(jpg)/2]}, front, "cover.png", one, 0, []string{"cover.jpg"}},
		{"broken, nothing embedded", map[string][]byte{"cover.jpg": []byte("no picture")}, nil, "", nil, 0, []string{"cover.jpg"}},
		{"next best", map[string][]byte{"cover.jpg": nil, "folder.jpg": jpg}, front, "cover.jpg", jpg, 0, []string{"cover.jpg"}},
		{"huge", map[string][]byte{"cover.png": huge}, front, "cover.png", huge, 0, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			folders := coverFolders(t, c.tracks)
			for name, data := range c.files {
				if err := os.WriteFile(filepath.Join(folders[model.RootInbox], "new album", name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			inbox := testkit.Tree(t, folders[model.RootInbox])

			preview := kontor(t, "preview", "new album")
			for _, name := range c.stay {
				if !strings.Contains(preview, "stays behind: "+name) {
					t.Errorf("preview does not leave %s:\n%s", name, preview)
				}
			}

			kontor(t, "apply", "1")
			album := filepath.Join(folders[model.RootLibrary], tidyAlbum)
			covers := coversIn(t, album)
			if c.file == "" && len(covers) != 0 {
				t.Errorf("covers %v", covers)
			}
			if c.file != "" {
				got, err := os.ReadFile(filepath.Join(album, c.file))
				if err != nil || !bytes.Equal(got, c.want) || len(covers) != 1 {
					t.Errorf("cover %v: %d bytes, %v", covers, len(got), err)
				}
			}
			if got := embedded(t, filepath.Join(album, tidyTrack)); len(got) != c.kept {
				t.Errorf("%d pictures, want %d", len(got), c.kept)
			}
			leftIn(t, inbox, testkit.Tree(t, folders[model.RootInbox]))
			kontor(t, "undo", "1")
			if got := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Errorf("inbox differs after undo: %v", got)
			}
		})
	}
}

// hugePicture is a valid picture over the limit of 64 megapixels.
func hugePicture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed} // the content does not matter
	if err := encoder.Encode(&out, image.NewGray(image.Rect(0, 0, 8001, 8001))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
