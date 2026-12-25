package web_test

import (
	"bytes"
	"context"
	"html"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A row of the music shows its cover, as a small JPEG of its own address;
// without one the placeholder stays (#184).
func TestInboxMusicCover(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	for _, folder := range []string{"bootleg/With ü", "bootleg/Without"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, "01.flac"), model.Tags{model.TagAlbum: {"Fog"}})
	}
	if err := os.WriteFile(filepath.Join(folders[model.RootInbox], "bootleg/With ü/cover.jpg"), testkit.Cover(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}

	_, page := get(t, server, "/eingang", "de")
	address := regexp.MustCompile(`<img src="(/eingang/cover\?[^"]*)" alt=""`).FindAllStringSubmatch(page, -1)
	if len(address) != 1 || !strings.Contains(html.UnescapeString(address[0][1]), "bootleg%2FWith+%C3%BC") {
		t.Fatalf("want one picture, of bootleg/With: %v\n%s", address, page)
	}

	code, picture := get(t, server, html.UnescapeString(address[0][1]), "de")
	if code != http.StatusOK || !strings.HasPrefix(picture, "\xff\xd8") {
		t.Errorf("the picture: %d, %d bytes, want a JPEG", code, len(picture))
	}
	if code, _ := get(t, server, "/eingang/cover?folder=bootleg%2FWithout", "de"); code != http.StatusNotFound {
		t.Errorf("no picture: %d", code)
	}
}

// The address of a picture changes with the picture, also when the newest
// write of the folder stays: else the browser shows the old one.
func TestInboxMusicCoverAddress(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	dir := filepath.Join(folders[model.RootInbox], "bootleg/A")

	track := func() {
		testkit.Audio(t, filepath.Join(dir, "01.flac"), model.Tags{model.TagAlbum: {"Fog"}})
	}
	address := func() string {
		if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		_, page := get(t, server, "/eingang", "de")
		found := regexp.MustCompile(`<img src="(/eingang/cover\?[^"]*)"`).FindStringSubmatch(page)
		if found == nil {
			t.Fatalf("no picture:\n%s", page)
		}
		return found[1]
	}
	track()
	for name, shade := range map[string]uint8{"cover.png": 40, "folder.png": 220} {
		img := image.NewGray(image.Rect(0, 0, 2, 2))
		for i := range img.Pix {
			img.Pix[i] = shade
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(20 * time.Millisecond) // the track is the newest write
	track()

	first := address()
	if err := os.Remove(filepath.Join(dir, "cover.png")); err != nil {
		t.Fatal(err)
	}
	if second := address(); second == first {
		t.Errorf("another picture at the same address %s", first)
	}
}
