package scan_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kontor/internal/files/audio"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A file made to fill the memory with its tags is refused, and those beside it
// are read as ever.
func TestTagsTooLarge(t *testing.T) {
	const tooLarge = "tags are too large"
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], "a")
	testkit.Audio(t, filepath.Join(dir, "good.mp3"), model.Tags{"TITLE": {"One"}, "LYRICS": {strings.Repeat("la ", 100_000)}})
	testkit.Audio(t, filepath.Join(dir, "text.mp3"), model.Tags{"TITLE": {strings.Repeat("a", 2<<20)}})
	testkit.Audio(t, filepath.Join(dir, "subtitle.m4b"), model.Tags{"MOOD": {strings.Repeat("a", 2<<20)}})
	testkit.OldSubtitle(t, filepath.Join(dir, "subtitle.m4b"), "MOOD", strings.Repeat("b", 3<<19))
	manySubtitles(t, filepath.Join(dir, "many.m4b"), 20, 100<<10)
	largeTitle(t, filepath.Join(dir, "memory.mp3"), 60<<20)

	// The error is that of the first bad file; each says its own.
	found, err := scan.Folder(folders, model.Place{Root: model.RootInbox, Rel: "a"})
	if len(found.Tracks) != 5 {
		t.Fatalf("%d tracks, %v", len(found.Tracks), err)
	}
	for _, track := range found.Tracks {
		name, want := filepath.Base(track.Place.Rel), tooLarge
		if name == "good.mp3" {
			want = ""
		}
		if !strings.Contains(track.Problem, want) || want == "" && track.Problem != "" {
			t.Errorf("%s: problem %q, want %q", name, track.Problem, want)
		}
		if _, err := scan.Tags(filepath.Join(dir, name)); (err == nil) != (want == "") {
			t.Errorf("%s: tags: %v", name, err)
		}
	}
}

// The bound holds for all subtitles together, before they are read.
func TestManySubtitlesUnread(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.m4b")
	manySubtitles(t, path, 200, 1000<<10)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := audio.Subtitle(path); !errors.Is(err, audio.ErrTags) {
		t.Errorf("got %v", err)
	}
	runtime.ReadMemStats(&after)
	if took := after.TotalAlloc - before.TotalAlloc; took > 4*audio.MaxTags {
		t.Errorf("took %d MB", took>>20)
	}
}

// manySubtitles writes an M4B file with this many "©st3" of size bytes each.
func manySubtitles(t *testing.T, path string, many, size int) {
	t.Helper()
	box := func(kind string, content []byte) []byte {
		return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(content)+8)), kind...), content...)
	}
	testkit.Audio(t, path, model.Tags{"TITLE": {"One"}})
	sound, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// A second "moov" is walked like the first.
	value := append([]byte("\x00\x00\x00\x01\x00\x00\x00\x00"), bytes.Repeat([]byte("a"), size)...)
	items := bytes.Repeat(box("\xa9st3", box("data", value)), many)
	meta := box("meta", append([]byte("\x00\x00\x00\x00"), box("ilst", items)...))
	if err := os.WriteFile(path, append(sound, box("moov", box("udta", meta))...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Pictures that need too much memory are none, and not asked for again.
func TestPicturesTooLarge(t *testing.T) {
	folders := testkit.Folders(t)
	largeTitle(t, filepath.Join(folders[model.RootInbox], "a.mp3"), 120<<20)
	cover, err := scan.SmallCover(folders, model.Place{Root: model.RootInbox, Rel: "a.mp3"})
	if err != nil || len(cover.Thumb) > 0 {
		t.Errorf("small cover of %d bytes, %v", len(cover.Thumb), err)
	}
	cover, err = scan.Cover(folders, model.Place{Root: model.RootInbox, Rel: "a.mp3"})
	if err != nil || len(cover.Thumb) > 0 {
		t.Errorf("cover of %d bytes, %v", len(cover.Thumb), err)
	}
}

// largeTitle writes an MP3 file with a title of n bytes, more than TagLib would
// write.
func largeTitle(t *testing.T, path string, n int) {
	t.Helper()
	testkit.Audio(t, path, nil)
	sound, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// ID3v2.4 has sizes of seven bits a byte.
	size := func(n int) []byte {
		return binary.BigEndian.AppendUint32(nil, uint32(n&0x7f|n<<1&0x7f00|n<<2&0x7f0000|n<<3&0x7f000000))
	}
	const latin = "\x00"
	frame := append(append([]byte("TIT2"), size(n+1)...), "\x00\x00"+latin...)
	frame = append(frame, bytes.Repeat([]byte("a"), n)...)
	tag := append([]byte("ID3\x04\x00\x00"), size(len(frame))...)
	if err := os.WriteFile(path, append(append(tag, frame...), sound...), 0o600); err != nil {
		t.Fatal(err)
	}
}
