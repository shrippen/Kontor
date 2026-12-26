package fpcalc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// fake is a client of a script that runs body in place of fpcalc.
func fake(t *testing.T, body string) *Client {
	t.Helper()
	script := filepath.Join(t.TempDir(), Program)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, err := New(script)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestPrint(t *testing.T) {
	client := fake(t, `printf '{"duration": 2.5, "fingerprint": "AQAD"}'`)
	got, length, err := client.Print(context.Background(), "/x.flac")
	if err != nil || got != "AQAD" || length != 2500*time.Millisecond {
		t.Errorf("%q %v %v", got, length, err)
	}

	// A file fpcalc cannot decode has none.
	got, _, err = fake(t, "printf broken >&2; exit 2").Print(context.Background(), "/x.flac")
	if err != nil || got != "" {
		t.Errorf("broken: %q %v", got, err)
	}
	// One cut off gives the fingerprint of what is there, and fails.
	got, _, err = fake(t, `printf '{"duration": 2.5, "fingerprint": "AQAD"}'; exit 3`).Print(context.Background(), "/x.flac")
	if err != nil || got != "AQAD" {
		t.Errorf("cut off: %q %v", got, err)
	}
	if _, _, err := fake(t, "kill -9 $$").Print(context.Background(), "/x.flac"); !errors.Is(err, ErrStopped) {
		t.Errorf("killed: %v", err)
	}
	if _, _, err := fake(t, "printf what").Print(context.Background(), "/x.flac"); err == nil {
		t.Error("no JSON, no error")
	}
	if _, _, err := fake(t, "head -c 3000000 /dev/zero").Print(context.Background(), "/x.flac"); err == nil {
		t.Error("endless output, no error")
	}
	if _, err := New("/nowhere/fpcalc"); !errors.Is(err, ErrMissing) {
		t.Errorf("missing: %v", err)
	}
}

// A name like a switch reaches the program as a path.
func TestPrintName(t *testing.T) {
	client := fake(t, `case "$2" in /*/-help) printf '{"duration": 1, "fingerprint": "A"}';; esac`)
	if got, _, err := client.Print(context.Background(), "-help"); err != nil || got != "A" {
		t.Errorf("%q %v", got, err)
	}
}

// The real program on a tone sequence.
func TestPrintReal(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skip(err)
	}
	file := filepath.Join(t.TempDir(), "tones.wav")
	tones := "sine=frequency=440:duration=4[a];sine=frequency=660:duration=4[b];[a][b]concat=n=2:v=0:a=1"
	if out, err := exec.Command("ffmpeg", "-v", "error", "-filter_complex", tones, file).CombinedOutput(); err != nil {
		t.Skipf("no tones: %v %s", err, out)
	}
	got, length, err := client.Print(context.Background(), file)
	if err != nil || got == "" || length.Round(time.Second) != 8*time.Second {
		t.Errorf("%q %v %v", got, length, err)
	}
}

// Raw asks for numbers of the first minute, signed or not.
func TestRaw(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.flac")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := fake(t, `case "$1 $2 $3 $4" in "-raw -json -length 30") printf '{"duration": 2.5, "fingerprint": [1, 4294967295, -2]}';; esac`)
	got, length, err := client.Raw(context.Background(), file)
	if err != nil || length != 2500*time.Millisecond || !slices.Equal(got, []uint32{1, 4294967295, 4294967294}) {
		t.Errorf("%v %v %v", got, length, err)
	}

	got, _, err = fake(t, "exit 2").Raw(context.Background(), file)
	if err != nil || len(got) != 0 {
		t.Errorf("broken: %v %v", got, err)
	}
	if _, _, err := client.Raw(context.Background(), file+"-gone"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("gone: %v", err)
	}
}
