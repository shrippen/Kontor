package ffmpeg

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"kontor/internal/testkit"
)

// A tone that stops is loud at its end, one that fades out is not; a failing
// ffmpeg tells nothing.
func TestEndLevel(t *testing.T) {
	dir := t.TempDir()
	loud, faded := filepath.Join(dir, "loud.mp3"), filepath.Join(dir, "faded.mp3")
	testkit.Broken(t, loud, testkit.Loud)
	testkit.Broken(t, faded, testkit.Faded)
	client, err := New(Program)
	if err != nil {
		t.Fatal(err)
	}

	high, err := client.EndLevel(context.Background(), loud)
	low, err2 := client.EndLevel(context.Background(), faded)
	if err != nil || err2 != nil || high < -30 || low > -60 {
		t.Errorf("loud %.1f %v, faded %.1f %v", high, err, low, err2)
	}

	for name, body := range map[string]string{"fails": "exit 1", "says nothing": "exit 0"} {
		if level, err := fake(t, body).EndLevel(context.Background(), loud); err == nil {
			t.Errorf("%s: %.1f", name, level)
		}
	}
}

// Channels that take each other out are no silence.
func TestEndLevelOutOfPhase(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "phase.wav")
	out, err := exec.Command(Program, "-v", "error", "-f", "lavfi", "-i", "sine=duration=2",
		"-af", "pan=stereo|c0=c0|c1=-1*c0", path).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	if level, err := client.EndLevel(context.Background(), path); err != nil || level < -30 {
		t.Errorf("%.1f %v", level, err)
	}
}

// vbrEnd writes a VBR MP3 without a frame count that starts silent, so ffmpeg
// takes it for far longer than it is, and then is noise to its end or faded.
func vbrEnd(t *testing.T, path, fade string) {
	t.Helper()
	out, err := exec.Command(Program, "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=3",
		"-f", "lavfi", "-i", "anoisesrc=r=44100:d=20:a=0.5:seed=1,aformat=channel_layouts=stereo"+fade,
		"-filter_complex", "concat=v=0:a=1", "-q:a", "4", "-write_xing", "0", "-id3v2_version", "0", path).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
}

// The end is found although a jump near the guessed end lands behind the file.
func TestEndLevelGuessedTooLong(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	loud, faded := filepath.Join(dir, "loud.mp3"), filepath.Join(dir, "faded.mp3")
	vbrEnd(t, loud, "")
	vbrEnd(t, faded, ",afade=t=out:st=17:d=2")

	high, err := client.EndLevel(context.Background(), loud)
	low, err2 := client.EndLevel(context.Background(), faded)
	if err != nil || err2 != nil || high < -30 || low > -60 {
		t.Errorf("loud %.1f %v, faded %.1f %v", high, err, low, err2)
	}
}
