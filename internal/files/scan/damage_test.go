package scan

import (
	"bytes"
	"context"
	"encoding/binary"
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
	for _, name := range []string{"noise.flac", "noise.mp3", "plain.mp3", "noise.ogg", "noise.opus", "noise.m4a", "chapters.m4b", "noise.wav"} {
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
		// The FLAC lasts one second: a third of it would be the last moment.
		if got := checked(t, name, data[:len(data)/2]); got != model.Cut {
			t.Errorf("%s: half is %q", name, got)
		}
	}

	// An MP4 that ends between two boxes lacks one it needs.
	for _, name := range []string{"noise.m4a", "chapters.m4b"} {
		mp4 := sample(t, name)
		for n := 1; n < len(mp4); n++ {
			if got := checked(t, name, mp4[:n]); got == model.Whole {
				t.Errorf("%s: %d of %d bytes are whole", name, n, len(mp4))
			}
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

// Files that do not say how long they are: what a download left that had
// its space reserved (zeros up to the end), and a start that is missing.
func TestCheckNoLength(t *testing.T) {
	mp3, flac, ogg := sample(t, "plain.mp3"), sample(t, "plain.flac"), sample(t, "noise.ogg")
	if got := checked(t, "plain.flac", flac); got != model.Whole {
		t.Errorf("plain.flac: %q", got)
	}
	zeros := make([]byte, 100_000)
	if got := checked(t, "a.mp3", slices.Concat(mp3, zeros)); got != model.Cut {
		t.Errorf("MP3 with zeros up to the end: %q", got)
	}

	// The break may lie in the head of a frame, and the first frame may say
	// that it knows no number.
	last := len(mp3) / 2
	for mp3Frame(mp3[last:]) == 0 || firstFrame(mp3, last, last+1) < 0 {
		last++
	}
	for n := range 4 {
		if got := checked(t, "a.mp3", slices.Concat(mp3[:last+n], zeros)); got != model.Cut {
			t.Errorf("MP3 with %d bytes of a head, then zeros: %q", n, got)
		}
	}
	silent := slices.Clone(sample(t, "noise.mp3"))
	at := bytes.Index(silent, []byte("Info"))
	if at < 0 {
		at = bytes.Index(silent, []byte("Xing"))
	}
	silent[at+7] &^= 1
	if got := checked(t, "a.mp3", slices.Concat(silent[:len(silent)/2], zeros)); got != model.Cut {
		t.Errorf("MP3 without a number in its first frame, then zeros: %q", got)
	}

	// Other data behind the sound, e.g. an index some program left, is none.
	index := bytes.Repeat([]byte{0, 0, 0, 0xea, 0, 0, 0, 0}, 10_000)
	if got := checked(t, "a.mp3", slices.Concat(mp3, index)); got != model.Whole {
		t.Errorf("MP3 with an index behind it: %q", got)
	}

	head := flacStarts(t, flac)
	if got := checked(t, "a.flac", slices.Concat(flac[:head[3]], zeros)); got != model.Cut {
		t.Errorf("FLAC with three frames, then zeros: %q", got)
	}
	if got := checked(t, "a.flac", slices.Concat(flac[:head[0]], flac[head[1]:])); got != model.Holed {
		t.Errorf("FLAC without its first frame: %q", got)
	}

	second := bytes.Index(ogg[4:], []byte("OggS")) + 4
	third := bytes.Index(ogg[second+4:], []byte("OggS")) + second + 4
	for _, from := range []int{second, third} {
		if got := checked(t, "a.ogg", ogg[from:]); got != model.Holed {
			t.Errorf("Ogg from page at %d on: %q", from, got)
		}
	}
}

// flacStarts returns where the frames of a FLAC begin.
func flacStarts(t *testing.T, data []byte) (at []int) {
	t.Helper()
	for i := range data {
		if head, ok := flacHead(data[i:]); ok && head.number == uint64(len(at)) {
			at = append(at, i)
		}
	}
	if len(at) < 5 {
		t.Fatalf("%d frames", len(at))
	}
	return at
}

// Whole files with something around the sound that players pass over.
func TestCheckAround(t *testing.T) {
	id3 := slices.Concat([]byte("ID3\x03\x00\x00\x00\x00\x00\x0a"), make([]byte, 10))
	old := append([]byte("TAG"), make([]byte, 125)...)
	wav := sample(t, "noise.wav")
	big := slices.Concat([]byte("RF64\xff\xff\xff\xffWAVE"), wav[12:])
	for name, data := range map[string][]byte{
		"tag before.ogg": slices.Concat(id3, sample(t, "noise.ogg")), "tag before.wav": slices.Concat(id3, wav), "rf64.wav": big,
		"tag behind.m4a": slices.Concat(sample(t, "noise.m4a"), old), "zeros behind.ogg": slices.Concat(sample(t, "noise.ogg"), make([]byte, 128)), "zero behind.ogg": slices.Concat(sample(t, "noise.ogg"), make([]byte, 1)),
		"tag behind.flac": slices.Concat(sample(t, "noise.flac"), old),
	} {
		if got := checked(t, name, data); got != model.Whole {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A page of a website saved under the name of a song is no song.
func TestCheckAlien(t *testing.T) {
	page := slices.Repeat([]byte("<html>Not found</html>\n"), 50)
	for _, name := range []string{"a.flac", "a.mp3", "a.ogg", "a.opus", "a.m4a", "a.m4b", "a.wav"} {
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

// An MP4 need not begin with "ftyp", as old QuickTime did not: whole it is
// none the less, and cut it is told.
func TestCheckNoFtyp(t *testing.T) {
	data := sample(t, "noise.m4a")
	bare := data[binary.BigEndian.Uint32(data):]
	if got := checked(t, "a.m4a", bare); got != model.Whole {
		t.Errorf("whole: %q", got)
	}
	if got := checked(t, "a.m4a", bare[:len(bare)*2/3]); got != model.Cut {
		t.Errorf("cut: %q", got)
	}
}
