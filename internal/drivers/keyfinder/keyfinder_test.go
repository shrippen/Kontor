package keyfinder

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// wave is the sound of every file.
type wave string

func (w wave) Wave(context.Context, string) ([]byte, error) { return []byte(w), nil }

// fake is a client of a script that runs body in place of keyfinder-cli.
func fake(t *testing.T, body string) *Client {
	t.Helper()
	script := filepath.Join(t.TempDir(), Program)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, err := New(script, wave("RIFF"))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// The answers are those of keyfinder-cli 1.1.5: silence is an empty line.
func TestKey(t *testing.T) {
	for body, want := range map[string]string{
		"echo A": "A", "echo Abm": "G#m", "echo Bb": "A#", "echo F": "F", "echo Cm": "Cm",
		"echo": "", "echo what": "", "echo broken >&2; exit 1": "",
	} {
		if got, err := fake(t, body).Key(context.Background(), "/x.flac"); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", body, got, err, want)
		}
	}

	if _, err := fake(t, "kill -9 $$").Key(context.Background(), "/x.flac"); !errors.Is(err, ErrStopped) {
		t.Errorf("killed: %v", err)
	}
	if _, err := New("/nowhere/keyfinder-cli", wave("")); !errors.Is(err, ErrMissing) {
		t.Errorf("missing: %v", err)
	}
}

// The program reads the sound that was prepared, never the file itself; it is
// not started without one.
func TestKeySound(t *testing.T) {
	client := fake(t, `[ "$1 $(cat "$1")" = "/dev/stdin RIFF" ] && echo C`)
	if got, err := client.Key(context.Background(), "/x.wma"); err != nil || got != "C" {
		t.Errorf("%q %v", got, err)
	}

	client = fake(t, "echo C")
	client.sound = wave("")
	if got, err := client.Key(context.Background(), "/x.flac"); err != nil || got != "" {
		t.Errorf("no sound: %q %v", got, err)
	}
}
