package testkit

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// Ending is how the sound of a file ends.
type Ending int

const (
	Loud Ending = iota
	Faded
)

// midFrame is how many bytes Broken takes off, less than one frame.
const midFrame = 100

// Broken writes three seconds of a tone as an MP3 that does not say how long
// it is and ends inside a frame. It skips the test without ffmpeg.
func Broken(t *testing.T, path string, end Ending) {
	t.Helper()
	sound := "sine=frequency=440:duration=3"
	if end == Faded {
		sound += ",afade=t=out:st=1.5:d=1"
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", sound,
		"-b:a", "128k", "-write_xing", "0", "-id3v2_version", "0", path).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	data, err := os.ReadFile(path)
	check(t, err)
	check(t, os.WriteFile(path, data[:len(data)-midFrame], 0o644))
}

// GuessedLength is how long the sound of Guessed is.
const GuessedLength = 23 * time.Second

// Guessed writes an MP3 of changing bit rate that does not say how long it is:
// silence and then noise, so that who goes by the first bit rate takes it for
// far longer. It skips the test without ffmpeg.
func Guessed(t *testing.T, path string, end Ending) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip(err)
	}
	noise := "anoisesrc=r=44100:d=20:a=0.5:seed=1,aformat=channel_layouts=stereo"
	if end == Faded {
		noise += ",afade=t=out:st=17:d=2"
	}
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=3",
		"-f", "lavfi", "-i", noise, "-filter_complex", "concat=v=0:a=1",
		"-q:a", "4", "-write_xing", "0", "-id3v2_version", "0", path).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
}
