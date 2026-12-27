package files_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A drive that hangs is given up on; a lease holds the open up like one.
func TestOpenToneSlow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "1.flac")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	folders, place := files.Folders{model.RootLibrary: dir}, model.Place{Root: model.RootLibrary, Rel: "1.flac"}
	testkit.Lease(t, path)
	was := files.SetToneWait(time.Millisecond)
	defer files.SetToneWait(was)

	testkit.Within(t, func() {
		if _, _, _, err := files.OpenTone(folders, place); !errors.Is(err, files.ErrSlow) {
			t.Errorf("held: %v", err)
		}
		// Once the holder lets go, it opens.
		files.SetToneWait(was)
		file, abs, _, err := files.OpenTone(folders, place)
		if err != nil || abs != path {
			t.Fatalf("after: %q %v", abs, err)
		}
		file.Close()
	})
}

func TestBrowserType(t *testing.T) {
	for _, c := range []struct{ codec, name, want string }{
		{"flac", "1.FLAC", "audio/flac"},
		{"mpeg", "1.mp3", "audio/mpeg"},
		{"aac", "1.m4a", "audio/mp4"},
		{"alac", "1.m4a", ""},
		{"pcm", "1.wav", "audio/wav"},
		{"pcm", "1.aiff", ""},
		{"ape", "1.ape", ""},
		{"wma2", "1.wma", ""},
		{"wavpack", "1.wv", ""},
	} {
		if got := files.BrowserType(c.codec, c.name); got != c.want {
			t.Errorf("%s %s: %q", c.codec, c.name, got)
		}
	}
}
