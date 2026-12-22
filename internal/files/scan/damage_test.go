package scan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// sample is a file of noise; ffmpeg made them.
func sample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checked(t *testing.T, name string, data []byte) model.Damage {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := check(file)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A whole file is whole, also with old tags behind the sound.
func TestCheckWhole(t *testing.T) {
	old := append([]byte("TAG"), make([]byte, 125)...)
	ape := append([]byte("APETAGEX\xd0\x07\x00\x00\x20\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), make([]byte, 8)...)
	for _, name := range []string{"noise.flac", "noise.mp3", "plain.mp3", "noise.ogg", "noise.opus", "noise.m4a", "noise.wav"} {
		data := sample(t, name)
		if got := checked(t, name, data); got != model.Whole {
			t.Errorf("%s: %q", name, got)
		}
		if filepath.Ext(name) != ".mp3" {
			continue
		}
		for what, tail := range map[string][]byte{"ID3v1": old, "APE": ape, "APE and ID3v1": slices.Concat(ape, old), "zeros": make([]byte, 3000)} {
			if got := checked(t, name, slices.Concat(data, tail)); got != model.Whole {
				t.Errorf("%s with %s: %q", name, what, got)
			}
		}
		if got := checked(t, name, slices.Concat([]byte("ID3\x03\x00\x00\x00\x00\x00\x0a"), make([]byte, 10), data)); got != model.Whole {
			t.Errorf("%s with ID3v2: %q", name, got)
		}
	}
}

// A file that breaks off anywhere is never whole. An MP3 that does not say
// how long it is may end between two frames unseen.
func TestCheckCut(t *testing.T) {
	for _, name := range []string{"noise.flac", "noise.mp3", "noise.ogg", "noise.opus", "noise.m4a", "noise.wav"} {
		data := sample(t, name)
		for n := 0; n < len(data); n += max(1, len(data)/60) {
			if got := checked(t, name, data[:n]); got == model.Whole {
				t.Errorf("%s: %d of %d bytes are whole", name, n, len(data))
			}
		}
		if got := checked(t, name, data[:len(data)*2/3]); got != model.Cut {
			t.Errorf("%s: two thirds are %q", name, got)
		}
	}

	// An MP4 that ends between two boxes lacks one it needs.
	m4a := sample(t, "noise.m4a")
	for n := 1; n < len(m4a); n++ {
		if got := checked(t, "noise.m4a", m4a[:n]); got == model.Whole {
			t.Errorf("noise.m4a: %d of %d bytes are whole", n, len(m4a))
		}
	}

	data := sample(t, "plain.mp3")
	unseen := 0
	for n := len(data) / 2; n < len(data); n++ {
		if checked(t, "plain.mp3", data[:n]) == model.Whole {
			unseen++
		}
	}
	if frames := len(data) / 2 / mp3Frame(data); unseen > frames+1 {
		t.Errorf("%d cuts unseen, want at most one for each of %d frames", unseen, frames)
	}
}

// A hole in the middle, taken out or filled with zeros, shows; in FLAC and
// Ogg so does a single bit.
func TestCheckHoled(t *testing.T) {
	for _, name := range []string{"noise.flac", "noise.mp3", "plain.mp3", "noise.ogg", "noise.opus"} {
		data := sample(t, name)
		from, to := len(data)/2, len(data)/2+1000
		if got := checked(t, name, slices.Concat(data[:from], data[to:])); got != model.Holed {
			t.Errorf("%s with 1000 bytes missing: %q", name, got)
		}
		zeros := slices.Clone(data)
		clear(zeros[from:to])
		if got := checked(t, name, zeros); got != model.Holed {
			t.Errorf("%s with 1000 zeros: %q", name, got)
		}
		if filepath.Ext(name) == ".mp3" {
			continue
		}
		for at := from; at < to; at += 37 {
			bit := slices.Clone(data)
			bit[at] ^= 1
			if got := checked(t, name, bit); got != model.Holed {
				t.Errorf("%s with a bit changed at %d: %q", name, at, got)
			}
		}
	}
}

// A page of a website saved under the name of a song is no song.
func TestCheckAlien(t *testing.T) {
	page := slices.Repeat([]byte("<html>Not found</html>\n"), 50)
	for _, name := range []string{"a.flac", "a.mp3", "a.ogg", "a.opus", "a.m4a", "a.wav"} {
		if got := checked(t, name, page); got != model.Alien {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := checked(t, "a.wv", page); got != model.Whole {
		t.Errorf("a format that is not checked: %q", got)
	}
}

// Damaged names the files below a folder; nil only where it cannot tell.
func TestDamaged(t *testing.T) {
	dir := t.TempDir()
	folders := files.Folders{model.RootInbox: dir}
	flac := sample(t, "noise.flac")
	for name, data := range map[string][]byte{"a/CD1/01.flac": flac, "a/CD2/01.flac": flac[:len(flac)/2], "a/note.txt": nil, "b/01.flac": flac} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for folder, want := range map[string][]model.Damaged{"a": {{File: "CD2/01.flac", What: model.Cut}}, "b": {}} {
		got, err := Damaged(context.Background(), folders, model.Place{Root: model.RootInbox, Rel: folder})
		if err != nil || got == nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v, want %v", folder, got, err, want)
		}
	}
}
