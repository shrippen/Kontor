package inbox

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

var (
	red   = color.RGBA{200, 30, 30, 255}
	green = color.RGBA{30, 200, 30, 255}
	blue  = color.RGBA{30, 30, 200, 255}
)

// plain is a picture of one colour.
func plain(t *testing.T, c color.Color, side int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// coverWorld holds folders in preview, each with one track and no picture.
type coverWorld struct{ *waitWorld }

func newCovers(t *testing.T, folders ...string) coverWorld {
	t.Helper()
	w := coverWorld{newWait(t)}
	for _, folder := range folders {
		w.track(t, folder+"/01.flac", nil)
	}
	return w
}

// track writes a track of the inbox, with embedded as its front cover.
func (w coverWorld) track(t *testing.T, rel string, embedded []byte) {
	t.Helper()
	path := filepath.Join(w.folders[model.RootInbox], rel)
	testkit.Audio(t, path, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	if embedded == nil {
		return
	}
	if err := taglib.WriteImageOptions(path, embedded, 0, "Front Cover", "", ""); err != nil {
		t.Fatal(err)
	}
}

func (w coverWorld) file(t *testing.T, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(w.folders[model.RootInbox], rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// hue is the colour the row of a folder shows for its cover: "red", "green",
// "blue", or "" for none. Its small picture must be there as its row says.
func (w coverWorld) hue(t *testing.T, folder string) string {
	t.Helper()
	rows, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	thumb, err := w.Cover(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Folder != folder {
			continue
		}
		if r.Cover == "" {
			if len(thumb) > 0 {
				t.Errorf("%s: a picture, but the row has none", folder)
			}
			return ""
		}
		img, err := jpeg.Decode(bytes.NewReader(thumb))
		if err != nil {
			t.Fatalf("%s: %v", folder, err)
		}
		red, green, blue, _ := img.At(0, 0).RGBA()
		switch top := max(red, green, blue); top {
		case red:
			return "red"
		case green:
			return "green"
		default:
			return "blue"
		}
	}
	t.Fatalf("rows %+v: no %s", rows, folder)
	return ""
}

// The cover of a row is the picture an import would take: the file in the
// folder, else the first picture in a track (#184).
func TestInboxCover(t *testing.T) {
	broken := []byte("no picture")
	huge := append(plain(t, red, 8), make([]byte, 21<<20)...)
	for _, c := range []struct {
		name, want string
		make       func(w coverWorld)
	}{
		{"no picture", "", func(coverWorld) {}},
		{"a file", "red", func(w coverWorld) { w.file(t, "preview/A/cover.png", plain(t, red, 8)) }},
		{"only embedded", "green", func(w coverWorld) { w.track(t, "preview/A/01.flac", plain(t, green, 8)) }},
		{"file before embedded", "red", func(w coverWorld) {
			w.track(t, "preview/A/01.flac", plain(t, green, 8))
			w.file(t, "preview/A/folder.png", plain(t, red, 8))
		}},
		{"a disc folder", "blue", func(w coverWorld) {
			w.track(t, "preview/A/CD2/01.flac", nil)
			w.file(t, "preview/A/CD2/cover.png", plain(t, blue, 8))
		}},
		{"the folder before its discs", "red", func(w coverWorld) {
			w.track(t, "preview/A/CD2/01.flac", nil)
			w.file(t, "preview/A/CD2/cover.png", plain(t, blue, 8))
			w.file(t, "preview/A/cover.png", plain(t, red, 8))
		}},
		{"a broken file, the next", "blue", func(w coverWorld) {
			w.file(t, "preview/A/cover.png", broken)
			w.file(t, "preview/A/folder.png", plain(t, blue, 8))
		}},
		{"a broken file, embedded", "green", func(w coverWorld) {
			w.track(t, "preview/A/01.flac", plain(t, green, 8))
			w.file(t, "preview/A/cover.png", broken)
		}},
		{"only broken", "", func(w coverWorld) { w.file(t, "preview/A/cover.jpg", broken) }},
		{"too big a file", "", func(w coverWorld) { w.file(t, "preview/A/cover.png", huge) }},
		{"too big in the track", "", func(w coverWorld) { w.track(t, "preview/A/02.mp3", huge) }},
		{"a link to nothing, the next", "blue", func(w coverWorld) {
			w.file(t, "preview/A/folder.png", plain(t, blue, 8))
			if err := os.Symlink("gone.png", filepath.Join(w.folders[model.RootInbox], "preview/A/cover.png")); err != nil {
				t.Fatal(err)
			}
		}},
		{"a link to nothing", "", func(w coverWorld) {
			if err := os.Symlink("gone.png", filepath.Join(w.folders[model.RootInbox], "preview/A/cover.png")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newCovers(t, "preview/A", "preview/B")
			w.file(t, "preview/B/cover.png", plain(t, blue, 8))
			c.make(w)
			w.pass(t, quietNow())

			if got := w.hue(t, "preview/A"); got != c.want {
				t.Errorf("cover %q, want %q", got, c.want)
			}
			if got := w.hue(t, "preview/B"); got != "blue" {
				t.Errorf("the other folder: %q", got)
			}
		})
	}
}

// Every lane of the music has its covers.
func TestInboxCoverLanes(t *testing.T) {
	folders := []string{"auto/A", "preview/A", "prepare/A", "bootleg/A"}
	w := newCovers(t, folders...)
	for _, folder := range folders {
		w.file(t, folder+"/cover.png", plain(t, red, 8))
	}
	w.pass(t, quietNow())

	for _, folder := range folders {
		if got := w.hue(t, folder); got != "red" {
			t.Errorf("%s: cover %q", folder, got)
		}
	}
}

func (w coverWorld) covered(t *testing.T) map[string]repos.KeptCover {
	t.Helper()
	kept, err := w.matches.Covers()
	if err != nil {
		t.Fatal(err)
	}
	return kept
}

// A folder is read again only once it changed, and its picture goes with it.
func TestInboxCoverFollows(t *testing.T) {
	w := newCovers(t, "preview/A")
	w.file(t, "preview/A/cover.png", plain(t, red, 8))
	w.pass(t, quietNow())

	if err := w.matches.SetCover(w.covered(t)["preview/A"].Unit, model.Cover{Color: "#000000", Thumb: []byte("kept")}, repos.CoverRead); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if thumb, _ := w.Cover("preview/A"); string(thumb) != "kept" {
		t.Error("an unchanged folder was read again")
	}

	w.file(t, "preview/A/cover.png", plain(t, green, 9))
	w.pass(t, quietNow())
	if got := w.hue(t, "preview/A"); got != "green" {
		t.Errorf("after the picture changed: %q", got)
	}

	inbox := w.folders[model.RootInbox]
	if err := os.Rename(filepath.Join(inbox, "preview/A"), filepath.Join(inbox, "preview/C")); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if got := w.hue(t, "preview/C"); got != "green" {
		t.Errorf("after the rename: %q", got)
	}
	if kept := w.covered(t); len(kept) != 1 {
		t.Errorf("after the rename: kept %v", kept)
	}

	if err := os.RemoveAll(filepath.Join(inbox, "preview/C")); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if kept := w.covered(t); len(kept) != 0 {
		t.Errorf("gone, but kept %v", slices.Collect(maps.Keys(kept)))
	}
}

// A pipe is waited for by whoever opens it: one with the name of a cover,
// also behind a link, holds up no pass.
func TestInboxCoverPipe(t *testing.T) {
	w := newCovers(t, "preview/A", "preview/B")
	w.file(t, "preview/B/cover.png", plain(t, blue, 8))
	dir := filepath.Join(w.folders[model.RootInbox], "preview/A")
	path := filepath.Join(dir, "cover.jpg")
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if end, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			end.Close()
		}
	})
	if err := os.Symlink("cover.jpg", filepath.Join(dir, "folder.jpg")); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- w.Pass(context.Background(), quietNow(), OnlySearch) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the pass still waits")
	}
	if got := w.hue(t, "preview/B"); got != "blue" {
		t.Errorf("the other folder: %q", got)
	}
	if got := w.hue(t, "preview/A"); got != "" {
		t.Errorf("the folder of the pipes: %q", got)
	}
}

// What could not be read is not kept as having no picture: it is tried again
// later, not at each pass, and said once.
func TestInboxCoverRetried(t *testing.T) {
	var said bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	w := newCovers(t, "preview/A")
	w.file(t, "preview/A/cover.png", plain(t, red, 8))
	current, err := w.holding(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lane := filepath.Join(w.folders[model.RootInbox], "preview")
	if err := os.Rename(lane, lane+".away"); err != nil {
		t.Fatal(err)
	}
	start := quietNow()
	for range 3 {
		if err := w.keepCovers(context.Background(), start, current, nil); err != nil {
			t.Fatal(err)
		}
	}
	if kept := w.covered(t); len(kept) != 0 {
		t.Errorf("kept though not read: %v", kept)
	}
	if n := strings.Count(said.String(), "cover of an inbox folder"); n != 1 {
		t.Errorf("said %d times:\n%s", n, said.String())
	}

	if err := os.Rename(lane+".away", lane); err != nil {
		t.Fatal(err)
	}
	w.pass(t, start)
	if got := w.hue(t, "preview/A"); got != "" {
		t.Errorf("read again at once: %q", got)
	}
	w.pass(t, start.Add(time.Hour))
	if got := w.hue(t, "preview/A"); got != "red" {
		t.Errorf("later: cover %q", got)
	}
}

// Of the pictures of a track the row shows the one an import takes out: that
// named the front, of the first track in playing order.
func TestInboxCoverFront(t *testing.T) {
	w := newCovers(t, "preview/A")
	dir := filepath.Join(w.folders[model.RootInbox], "preview/A")
	for name, number := range map[string]string{"01.flac": "2", "02.flac": "1", "03.flac": "3"} {
		testkit.Audio(t, filepath.Join(dir, name), model.Tags{model.TagAlbum: {"Fog"}, model.TagTrack: {number}})
	}
	for i, p := range []struct {
		kind string
		of   color.Color
	}{{"Back Cover", blue}, {"Front Cover", green}} {
		if err := taglib.WriteImageOptions(filepath.Join(dir, "02.flac"), plain(t, p.of, 8), i, p.kind, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := taglib.WriteImageOptions(filepath.Join(dir, "01.flac"), plain(t, red, 8), 0, "Front Cover", "", ""); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())

	if got := w.hue(t, "preview/A"); got != "green" {
		t.Errorf("cover %q, want the front of track 1", got)
	}
}

// A picture shown for a better one that could not be read is not the last
// word, also after a start.
func TestInboxCoverStandIn(t *testing.T) {
	w := newCovers(t, "preview/A")
	inbox := w.folders[model.RootInbox]
	w.file(t, "preview/A/folder.png", plain(t, blue, 8))
	if err := os.Symlink("../../art.png", filepath.Join(inbox, "preview/A/cover.png")); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if got := w.hue(t, "preview/A"); got != "blue" {
		t.Fatalf("while the better one is away: %q", got)
	}

	w.file(t, "art.png", plain(t, red, 8))
	w.misread = misread{}
	w.pass(t, quietNow())
	if got := w.hue(t, "preview/A"); got != "red" {
		t.Errorf("after a start: cover %q", got)
	}
}

// What is noted of a folder that is gone goes with it.
func TestInboxCoverForgotten(t *testing.T) {
	w := newCovers(t, "preview/A")
	dir := filepath.Join(w.folders[model.RootInbox], "preview/A")
	if err := os.Symlink("gone.png", filepath.Join(dir, "cover.png")); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if len(w.misread.by) != 1 {
		t.Fatalf("noted: %v", w.misread.by)
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())
	if len(w.misread.by) != 0 {
		t.Errorf("gone, but noted: %v", w.misread.by)
	}
}
