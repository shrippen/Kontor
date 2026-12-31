package scan_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	largeTitle(t, filepath.Join(dir, "memory.mp3"), 60<<20)

	// The error is that of the first bad file; each says its own.
	found, err := scan.Folder(folders, model.Place{Root: model.RootInbox, Rel: "a"})
	if len(found.Tracks) != 4 {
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

// Pictures that need too much memory are none, and not asked for again.
func TestPicturesTooLarge(t *testing.T) {
	folders := testkit.Folders(t)
	largeTitle(t, filepath.Join(folders[model.RootInbox], "a.mp3"), 120<<20)
	cover, err := scan.SmallCover(folders, model.Place{Root: model.RootInbox, Rel: "a.mp3"})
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
