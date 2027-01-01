package testkit

import (
	"os"
	"os/exec"
	"testing"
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
