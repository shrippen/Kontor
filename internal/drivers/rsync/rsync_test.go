package rsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake is a client of a script that runs body in place of rsync.
func fake(t *testing.T, body string) *Client {
	t.Helper()
	script := filepath.Join(t.TempDir(), "rsync")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, err := New(script)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// oddNames look like an option, a host, a pattern or a list of files.
var oddNames = []string{
	"plain.flac", "-delete.flac", "--remove-source-files", "host:path.flac", "host::module", "rsync:", "a b  c.flac",
	"Käse – Ünü.flac", "two\nlines.flac", "[2018] *?.flac", `back\slash.flac`, "'quote\".flac", "$(touch x).flac", "bad\xff.flac",
}

// Whatever the name, the copy has the content, the time and the rights of
// the file, the file stays, and nothing else appears.
func TestCopy(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skipf("no rsync here: %v", err)
	}
	when := time.Date(2001, 2, 3, 4, 5, 6, 789, time.UTC)
	for _, name := range oddNames {
		in, out := t.TempDir(), t.TempDir()
		from, to := filepath.Join(in, name), filepath.Join(out, name)
		if err := errors.Join(os.WriteFile(from, []byte("sound"), 0o600), os.Chmod(from, 0o440), os.Chtimes(from, when, when)); err != nil {
			t.Fatal(err)
		}

		if err := client.Copy(context.Background(), from, to); err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		data, err := os.ReadFile(to)
		if err != nil || string(data) != "sound" {
			t.Errorf("%q: %q %v", name, data, err)
			continue
		}
		info, err := os.Stat(to)
		if err != nil || !info.ModTime().Equal(when) || info.Mode().Perm() != 0o440 {
			t.Errorf("%q: %v %v %v", name, info.ModTime(), info.Mode(), err)
		}
		for _, dir := range []string{in, out} {
			if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
				t.Errorf("%q: %v %v", name, left, err)
			}
		}
	}
}

// A name given relative to the working folder may still start with "-".
func TestCopyRelative(t *testing.T) {
	client, err := New(Program)
	if err != nil {
		t.Skipf("no rsync here: %v", err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("-a:b", []byte("sound"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := client.Copy(context.Background(), "-a:b", "-c:d"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("-c:d"); err != nil {
		t.Error(err)
	}
}

// An error says what rsync said.
func TestCopyFails(t *testing.T) {
	err := fake(t, "echo 'No space left on device (28)' >&2; exit 11").Copy(context.Background(), "/a", "/b")
	if err == nil || !strings.Contains(err.Error(), "No space left") {
		t.Errorf("got %v", err)
	}
}

func TestCopyStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := fake(t, "sleep 30").Copy(ctx, "/a", "/b"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestMissing(t *testing.T) {
	if _, err := New("/no/rsync"); !errors.Is(err, errMissing) {
		t.Errorf("new: %v", err)
	}
	client := fake(t, "exit 0")
	if err := os.Remove(client.program); err != nil {
		t.Fatal(err)
	}
	if err := client.Copy(context.Background(), "/a", "/b"); !errors.Is(err, errMissing) {
		t.Errorf("copy: %v", err)
	}
}
