package scan

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// An entry stays while it is there itself: a file in it that goes while Kontor
// looks leaves it unread, not gone.
func TestOriginalsFileGoes(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"a/1.mp3", "b/1.mp3", "b/2.tmp"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(base, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	walk := func(root string, fn fs.WalkDirFunc) error {
		return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if entry.Name() == "2.tmp" && err == nil {
				err = os.Remove(path)
				if _, gone := entry.Info(); err == nil {
					err = gone
				}
			}
			return fn(path, entry, err)
		})
	}

	found, err := originals(context.Background(), files.Folders{model.RootBackup: base}, model.RootBackup, walk)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range found {
		got = append(got, one.Name+" "+string(one.Problem))
	}
	if want := []string{"a ", "b unread"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// soundOf has ffmpeg write a silent file of this many seconds and returns it.
func soundOf(t *testing.T, ext string, seconds string, options ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	path := filepath.Join(t.TempDir(), "x"+ext)
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", "anullsrc=r=22050:cl=mono"}, options...)
	if out, err := exec.Command("ffmpeg", append(args, "-t", seconds, path)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// apeTag is an APEv2 tag with a header, of an item of this size.
func apeTag(size int) []byte {
	const footer = 32
	end := func(flags uint32) []byte {
		out := append([]byte("APETAGEX"), make([]byte, footer-8)...)
		binary.LittleEndian.PutUint32(out[8:], 2000)
		binary.LittleEndian.PutUint32(out[12:], uint32(size+footer))
		binary.LittleEndian.PutUint32(out[20:], flags)
		return out
	}
	return slices.Concat(end(1<<31|1<<29), make([]byte, size), end(1<<31))
}

// A length is exact only where the head of the file accounts for all of it:
// what was joined to a file, as with cat, is heard by nothing but a decoder.
func TestEstimated(t *testing.T) {
	short, long := soundOf(t, ".mp3", "5"), soundOf(t, ".mp3", "60")
	id3v1 := append([]byte("TAG"), make([]byte, id3v1Size-3)...)
	wav, m4a := soundOf(t, ".wav", "2"), soundOf(t, ".m4a", "2")
	fragments := []string{"-movflags", "frag_keyframe", "-frag_duration", "500000"}
	indexed := []string{"-movflags", "frag_keyframe+global_sidx", "-frag_duration", "500000"}
	twice := []string{"-f", "lavfi", "-i", "anullsrc=r=22050:cl=mono", "-map", "0:a", "-map", "1:a"}
	// The last box in "moov" says it is longer than "moov" is.
	garbled := slices.Clone(m4a)
	size := garbled[bytes.LastIndex(garbled, []byte("udta"))-4:]
	binary.BigEndian.PutUint32(size, binary.BigEndian.Uint32(size)+8)
	// With chapters, a track of text beside that of sound.
	chapters, err := os.ReadFile("../../testkit/testdata/silence.m4b")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		data []byte
		want bool
	}{
		"whole.mp3":  {short, false},
		"id3v1.mp3":  {slices.Concat(short, id3v1), false},
		"ape.mp3":    {slices.Concat(short, apeTag(20<<10), id3v1), false},
		"joined.mp3": {slices.Concat(short, long), true},
		"tagged.mp3": {slices.Concat(short, id3v1, long, id3v1), true},
		"torn.mp3":   {long[:len(long)/2], true},
		"bare.mp3":   {soundOf(t, ".mp3", "5", "-write_xing", "0"), true},
		"raw.aac":    {soundOf(t, ".aac", "2"), true},
		"any.flac":   {soundOf(t, ".flac", "2"), true},
		"any.ogg":    {soundOf(t, ".ogg", "2"), true},
		"any.opus":   {soundOf(t, ".opus", "2", "-ar", "48000"), true},
		"whole.wav":  {wav, false},
		"joined.wav": {bytes.Repeat(wav, 2), true},
		"whole.m4a":  {m4a, false},
		"whole.m4b":  {soundOf(t, ".m4a", "2"), false},
		"joined.m4a": {bytes.Repeat(m4a, 2), true},
		"whole.aiff": {soundOf(t, ".aiff", "2"), false},

		"fragments.m4a":  {soundOf(t, ".m4a", "2", fragments...), true},
		"indexed.m4a":    {soundOf(t, ".m4a", "2", indexed...), true},
		"two tracks.m4a": {soundOf(t, ".m4a", "2", twice...), true},
		"garbled.m4a":    {garbled, true},
		"chapters.m4b":   {chapters, false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := Estimated(files.Folders{model.RootBackup: dir}, model.Place{Root: model.RootBackup, Rel: name})
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}

// The head of an APE tag counts to the tag, not to the sound: with and without
// such a tag a file is judged alike, to the last byte of the slack.
func TestEstimatedBeforeAPE(t *testing.T) {
	short := soundOf(t, ".mp3", "5")
	dir := t.TempDir()
	judged := func(data []byte) bool {
		if err := os.WriteFile(filepath.Join(dir, "x.mp3"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := Estimated(files.Folders{model.RootBackup: dir}, model.Place{Root: model.RootBackup, Rel: "x.mp3"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	seen := map[bool]bool{}
	for more := endSlack - 64; more <= endSlack+64; more++ {
		longer := slices.Concat(short, make([]byte, more))
		bare := judged(longer)
		seen[bare] = true
		if tagged := judged(slices.Concat(longer, apeTag(100))); tagged != bare {
			t.Fatalf("%d more: %v without the tag, %v with it", more, bare, tagged)
		}
	}
	if len(seen) != 2 {
		t.Error("the edge of the slack was not crossed")
	}
}

func TestReadThroughStops(t *testing.T) {
	folders := files.Folders{model.RootLibrary: t.TempDir()}
	if err := os.WriteFile(filepath.Join(folders[model.RootLibrary], "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := ReadThrough(ctx, folders, model.Place{Root: model.RootLibrary, Rel: "a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}
