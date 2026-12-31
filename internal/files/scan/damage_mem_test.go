package scan_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The check of a large file takes no more memory than that of a small one.
func TestCheckMemory(t *testing.T) {
	const large, most = 100 << 20, 8 << 20
	folders := testkit.Folders(t)
	for _, name := range []string{"x.mp3", "x.flac", "x.ogg"} {
		path := filepath.Join(folders[model.RootInbox], name)
		testkit.Audio(t, path, nil)
		if err := os.Truncate(path, large); err != nil {
			t.Fatal(err)
		}

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, _, err := scan.Check(folders, model.Place{Root: model.RootInbox, Rel: name}); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; took > most {
			t.Errorf("%s: took %d MB", name, took>>20)
		}
	}
}

// A picture file far too large is none, and not read.
func TestCoverHugeFile(t *testing.T) {
	const huge, most = 200 << 20, 1 << 20
	folders := testkit.Folders(t)
	path := filepath.Join(folders[model.RootInbox], "cover.jpg")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, huge); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	cover, err := scan.Cover(folders, model.Place{Root: model.RootInbox, Rel: "cover.jpg"})
	runtime.ReadMemStats(&after)
	if err != nil || len(cover.Thumb) > 0 {
		t.Errorf("cover of %d bytes, %v", len(cover.Thumb), err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > most {
		t.Errorf("took %d MB", took>>20)
	}
}

// A large scan of a cover is still one, for the catalogue of the music too.
func TestAlbumCoverLarge(t *testing.T) {
	folders := testkit.Folders(t)
	place := model.Place{Root: model.RootInbox, Rel: "cover.jpg"}
	path := filepath.Join(folders[model.RootInbox], place.Rel)
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewGray(image.Rect(0, 0, 300, 300)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	for size, want := range map[int64]bool{90 << 20: true, 101 << 20: false} {
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		cover, err := scan.AlbumCover(folders, model.Entry{Album: model.Album{Cover: model.CoverFile}, Picture: place})
		if err != nil || len(cover.Thumb) > 0 != want {
			t.Errorf("%d MB: %v, want a cover: %v", size>>20, err, want)
		}
	}
}
