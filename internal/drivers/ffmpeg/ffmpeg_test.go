package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

// fake is a client of a script that runs body in place of ffmpeg.
func fake(t *testing.T, body string) *Client {
	t.Helper()
	script := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, err := New(script)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// The outputs are those of ffmpeg 9.1, the log and the values: a tone of
// one second, silence, a tone whose loudest part is in the last 0.1 seconds,
// a file of four milliseconds, and two seconds loud, then two far quieter,
// which do not weigh.
func TestMeasure(t *testing.T) {
	// A copy: Go runs a test again only for files the test itself reads, not cat.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]model.Loudness{
		"sine":      {LUFS: -21.1, Peak: 0.124451, Blocks: 7},
		"silent":    {LUFS: -70},
		"late":      {LUFS: -29, Peak: 0.901571, Blocks: 27},
		"tiny":      {LUFS: -70, Peak: 0.124451},
		"halfquiet": {LUFS: -22.3, Peak: 0.124451, Blocks: 21},
	} {
		file := filepath.Join(dir, name)
		got, err := fake(t, fmt.Sprintf("cat '%s.values'; cat '%s.log' >&2", file, file)).Measure(context.Background(), "/x.flac")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.LUFS != want.LUFS || math.Abs(got.Peak-want.Peak) > 1e-6 || got.Blocks != want.Blocks || got.Unknown {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// What a tag says is no summary.
func TestTagsSpoofNothing(t *testing.T) {
	log := "[info]     comment         : Summary:\n    I:         -3.0 LUFS\n    Peak:      -1.0 dBFS\n"
	if got := totals(log); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// What does not decode has no loudness: ffmpeg fails, tells nothing, or
// crashes. A kill says nothing about the file.
func TestMeasureUnknown(t *testing.T) {
	for _, body := range []string{"exit 1", "exit 0", "ulimit -c 0; kill -SEGV $$"} {
		if got, err := fake(t, body).Measure(context.Background(), "/x.flac"); err != nil || !got.Unknown {
			t.Errorf("%q: %+v %v", body, got, err)
		}
	}
	if _, err := fake(t, "kill -9 $$").Measure(context.Background(), "/x.flac"); !errors.Is(err, ErrStopped) {
		t.Errorf("killed: %v, want ErrStopped", err)
	}
}

// The file is handed over as one argument behind "file:", whatever its name.
func TestMeasureArguments(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	client := fake(t, `printf '%s\n' "$@" > '`+log+`'; exit 1`)
	_, _ = client.Measure(context.Background(), "-y $(x); a.flac")

	got, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(got), "-i\nfile:-y $(x); a.flac\n") || !strings.HasPrefix(string(got), "-nostdin\n-hide_banner\n") {
		t.Errorf("%q %v", got, err)
	}
}

func TestMissing(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "ffmpeg")); !errors.Is(err, ErrMissing) {
		t.Errorf("new: %v", err)
	}

	client := fake(t, "exit 0")
	if err := os.Remove(client.program); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Measure(context.Background(), "/x.flac"); !errors.Is(err, ErrMissing) {
		t.Errorf("measure: %v", err)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := fake(t, "exec sleep 30").Measure(ctx, "/x.flac")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

// With the real program: a tone of 1 kHz, which lavfi makes at an eighth of
// full scale, and a file that is no sound.
func TestRealFFmpeg(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	tone := filepath.Join(t.TempDir(), "-tone.flac")
	made, err := exec.Command(client.program, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=1000:duration=3", "file:"+tone).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(made))
	}

	got, err := client.Measure(context.Background(), tone)
	if err != nil || got.Unknown || got.Blocks == 0 || math.Abs(got.LUFS+21) > 1 || math.Abs(got.Peak-0.125) > 0.01 {
		t.Errorf("tone: %+v %v", got, err)
	}

	if err := os.WriteFile(tone, []byte("no sound"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Measure(context.Background(), tone); err != nil || !got.Unknown {
		t.Errorf("no sound: %+v %v", got, err)
	}
}
