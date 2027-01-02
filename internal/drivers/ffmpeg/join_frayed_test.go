package ffmpeg

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/testkit"
)

// shorten takes bytes off the end of a file.
func shorten(t *testing.T, file string, bytes int) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data[:len(data)-bytes], 0o644); err != nil {
		t.Fatal(err)
	}
}

// Parts that lack only their last moment are joined up to there, wherever the
// file breaks off.
func TestJoinFrayed(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	whole := makeTone(t, c, filepath.Join(dir, "whole.mp3"), 2)

	frayed := map[string]Part{}
	for name, off := range map[string]int{"a few bytes.flac": 300, "a frame.flac": 3000, "more.flac": 9000,
		"a few bytes.mp3": 100, "odd.mp3": 1251, "ten frames.mp3": 10 * 209} {
		frayed[name] = makeTone(t, c, filepath.Join(dir, name), 5)
		shorten(t, frayed[name].File, off)
	}
	for name, off := range map[string]int{"untold.mp3": 0, "untold, a head left.mp3": 312} {
		frayed[name] = Part{File: filepath.Join(dir, name), Name: name}
		testkit.Broken(t, frayed[name].File, testkit.Faded)
		shorten(t, frayed[name].File, off)
	}

	for name, part := range frayed {
		part.Frayed = true
		for where, parts := range map[string][]Part{"last": {whole, part}, "first": {part, whole}, "alone": {part}} {
			if err := c.Join(t.Context(), parts, nil, filepath.Join(t.TempDir(), "book.m4b"), nil); err != nil {
				t.Errorf("%s, %s: %v", name, where, err)
			}
		}
	}
}

// However far ffmpeg reads ahead, which goes by the processors, the end it is
// not to look at stays out of the strict part: with blocks as the program flac
// makes them, and at a low rate, where an MP3 lacks the most.
func TestJoinFrayedAhead(t *testing.T) {
	c := realClient(t)
	for _, f := range []struct {
		name, rate string
		off        int
	}{
		{"44.flac", "44100", 3000}, {"44 more.flac", "44100", 9000}, {"48.flac", "48000", 100}, {"22.flac", "22050", 3000},
		{"8.mp3", "8000", 1289}, {"8 more.mp3", "8000", 1433},
	} {
		how := []string{"-ar", f.rate}
		if filepath.Ext(f.name) == ".flac" {
			how = append(how, "-frame_size", "4096")
		}
		part := makeTone(t, c, filepath.Join(t.TempDir(), f.name), 20, how...)
		shorten(t, part.File, f.off)
		part.Frayed = true
		for range 3 {
			if err := c.Join(t.Context(), []Part{part}, nil, filepath.Join(t.TempDir(), "book.m4b"), nil); err != nil {
				t.Errorf("%s: %v", f.name, err)
			}
		}
	}
}

// A file that cannot be reached is no damaged one: another try may help.
func TestJoinGone(t *testing.T) {
	c := realClient(t)
	part := Part{File: filepath.Join(t.TempDir(), "gone.mp3"), Name: "gone", Frayed: true}
	err := c.Join(t.Context(), []Part{part}, nil, filepath.Join(t.TempDir(), "book.m4b"), nil)
	if err == nil || errors.Is(err, ErrDecode) {
		t.Errorf("gone before: %v", err)
	}
	if err := c.readFrayed(t.Context(), part.File, time.Minute, io.Discard, "-f", "f32le"); err == nil || !away(err) {
		t.Errorf("gone after the first look: %v", err)
	}
}

// Nothing but the end is forgiven: not a break in the middle, nor two seconds.
func TestJoinFrayedOnly(t *testing.T) {
	c := realClient(t)
	for name, off := range map[string]int{"cut.mp3": 2 * 8000, "broken.mp3": 0, "broken.flac": 0} {
		part := makeTone(t, c, filepath.Join(t.TempDir(), name), 5)
		if part.Frayed = true; off > 0 {
			shorten(t, part.File, off)
		} else {
			damage(t, part.File, "junk")
		}
		if err := c.Join(t.Context(), []Part{part}, nil, filepath.Join(t.TempDir(), "book.m4b"), nil); !errors.Is(err, ErrDecode) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
