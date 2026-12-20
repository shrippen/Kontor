package scan_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A track that is gone when its picture is read gives an error, so the
// cover is tried again; not an empty cover that stays.
func TestCoverOfGoneTrack(t *testing.T) {
	folders := testkit.Folders(t)
	place := model.Place{Root: model.RootLibrary, Rel: "A/One/1.flac"}
	abs := filepath.Join(folders[model.RootLibrary], place.Rel)
	testkit.Audio(t, abs, model.Tags{"ALBUM": {"One"}})

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var picture bytes.Buffer
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	if err := taglib.WriteImage(abs, picture.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := scan.Cover(folders, place); err != nil {
		t.Fatalf("there: %v", err)
	}

	if err := os.Remove(abs); err != nil {
		t.Fatal(err)
	}
	if cover, err := scan.Cover(folders, place); err == nil {
		t.Errorf("gone: cover %+v, no error", cover)
	}
}
