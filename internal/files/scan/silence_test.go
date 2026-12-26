package scan

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
)

// The silence an encoder adds is what the head of an mp3 names, if ffmpeg
// leaves it out too: the sample decodes to 44100 of 40*1152 samples.
func TestSilence(t *testing.T) {
	sample, err := os.ReadFile("../../testkit/testdata/silence.mp3")
	if err != nil {
		t.Fatal(err)
	}
	const added = 45 * time.Millisecond // of 1980 samples, rounded
	head := bytes.Index(sample, []byte("Info"))
	version := bytes.Index(sample, []byte("Lavf"))
	with := func(at int, put string) []byte {
		out := slices.Clone(sample)
		copy(out[at:], put)
		return out
	}

	for name, c := range map[string]struct {
		data []byte
		want time.Duration
	}{
		"named.mp3":   {sample, added},
		"lame.mp3":    {with(version, "LAME"), added},
		"other.mp3":   {with(version, "Gogo"), 0},
		"no head.mp3": {with(head, "\x00\x00\x00\x00"), 0},
		"cut.mp3":     {sample[:version+10], 0},
		"empty.mp3":   {nil, 0},
		"any.flac":    {sample, 0},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		track := model.Track{Place: model.Place{Root: model.RootInbox, Rel: name}, Audio: model.Audio{SampleRate: 44100}}
		got, err := Silence(files.Folders{model.RootInbox: dir}, track)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}
