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

// printing is a fake that prints what ffmpeg once printed for a file: the
// log of opening it, then the values and the log of decoding it.
func printing(t *testing.T, name string, code int) *Client {
	t.Helper()
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	return fake(t, fmt.Sprintf(`file='%s'
case "$*" in
*ebur128*) cat "$file.values"; cat "$file.log" >&2; exit %d;;
esac
cat "$file.open" >&2
exit 1`, filepath.Join(dir, name), code))
}

// The outputs are those of ffmpeg 9.1: a sine of one second, silence, the
// sine cut short and a file that is no audio; then an MP3 of two seconds
// with a Lyrics3 tag or zeros behind the sound, a JPEG named PNG as its
// cover or a broken text in a tag or, as FLAC, an empty picture or one of
// no known kind (all healthy), with garbage in the middle, and cut in half, of which ffmpeg says nothing. Last, noise of ten
// seconds: an Ogg broken near its start, which ffmpeg says only while it
// opens the file, and a FLAC of nothing but zeros after its start.
func TestMeasure(t *testing.T) {
	for _, c := range []struct {
		output     string
		code       int
		lufs, peak float64
		blocks     int
		damage     string
	}{
		{"sine", 0, -21.1, 0.124451, 7, ""},
		{"silent", 0, -70, 0, 0, ""},
		{"cut", 0, 0, 0, 0, "invalid residual"},
		{"bad", 183, 0, 0, 0, "Cannot determine format of input 0:0 after EOF"},
		{"lyrics3", 0, -21.5, 0.118850, 17, ""},
		{"zeros", 0, -21.5, 0.118850, 17, ""},
		{"cover", 0, -21.5, 0.118850, 17, ""},
		{"nopic", 0, -21.5, 0.118850, 17, ""},
		{"kind", 0, -21.5, 0.118850, 17, ""},
		{"bom", 0, -21.5, 0.118850, 17, ""},
		{"early", 0, 0, 0, 0, "CRC mismatch!"},
		{"hollow", 0, 0, 0, 0, "ends after 0.0 of 10.0 seconds"},
		{"mid", 0, 0, 0, 0, "Header missing"},
		{"short", 0, 0, 0, 0, "ends after 0.9 of 2.0 seconds"},
	} {
		got, err := printing(t, c.output, c.code).Measure(context.Background(), "/x.flac")
		if err != nil {
			t.Errorf("%s: %v", c.output, err)
			continue
		}
		if math.Abs(got.LUFS-c.lufs) > 0.05 || math.Abs(got.Peak-c.peak) > 0.001 || got.Blocks != c.blocks || got.Damage != c.damage {
			t.Errorf("%s: %+v", c.output, got)
		}
	}
}

// What a tag says is no error, no length and no guess.
func TestTagsSpoofNothing(t *testing.T) {
	var r report
	for _, line := range []string{
		"[info]     lyrics          : [error] no",
		"[info]                     : [flac @ 0x1] [error] no",
		"[info]     comment         :   Duration: 01:00:00.00, start",
		"[info]     title           : [warning] Estimating duration from bitrate",
	} {
		r.opened(line)
		r.complain(line)
	}
	if r.damage != "" || r.length != 0 || r.guessed {
		t.Errorf("%+v", r)
	}
}

func TestLongMessage(t *testing.T) {
	got, err := fake(t, "echo '[error] "+strings.Repeat("ü", 500)+"' >&2\nexit 1").Measure(context.Background(), "/x.flac")
	if err != nil || got.Damage != strings.Repeat("ü", longestMessage) {
		t.Errorf("%q %v", got.Damage, err)
	}
}

// A failure that says nothing about the file is no damage: no error line,
// no output, or a kill.
func TestMeasureFails(t *testing.T) {
	for _, body := range []string{"exit 1", "exit 0", "echo '[error] half' >&2\nkill -9 $$"} {
		if got, err := fake(t, body).Measure(context.Background(), "/x.flac"); err == nil {
			t.Errorf("%q: %+v", body, got)
		}
	}
	if _, err := fake(t, "kill -9 $$").Measure(context.Background(), "/x.flac"); !errors.Is(err, ErrStopped) {
		t.Errorf("killed: %v, want ErrStopped", err)
	}
	// A crash may come from the file: no reason to try it for ever.
	if _, err := fake(t, "ulimit -c 0; kill -SEGV $$").Measure(context.Background(), "/x.flac"); err == nil || errors.Is(err, ErrStopped) {
		t.Errorf("crashed: %v", err)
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

	// ffmpeg writes other lines in pieces, and an error that falls between
	// two loses its mark: "LRA:   0.0 LUCRC mismatch!". So while it decodes
	// the log holds errors only, the values go to stdout.
	if !strings.Contains(string(got), "-loglevel\nlevel+error\n") || !strings.Contains(string(got), "framelog=quiet") {
		t.Errorf("other lines beside the errors: %q", got)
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
// full scale, and the same file cut short.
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
	if err != nil || got.Damage != "" || got.Blocks == 0 || math.Abs(got.LUFS+21) > 1 || math.Abs(got.Peak-0.125) > 0.01 {
		t.Errorf("tone: %+v %v", got, err)
	}

	info, err := os.Stat(tone)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(tone, info.Size()*2/3); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Measure(context.Background(), tone); err != nil || got.Damage == "" {
		t.Errorf("cut: %+v %v", got, err)
	}
}
