package program

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A program gets what it needs to run, and none of Kontor's keys.
func TestCommandKeepsSecrets(t *testing.T) {
	t.Setenv("KONTOR_SECRET_KEY", "secret")
	t.Setenv("KONTOR_NAVIDROME_PASSWORD", "secret")
	t.Setenv("LANG", "de_DE.UTF-8")
	t.Setenv("HOME", "/home/x")
	t.Setenv("TMPDIR", "") // put back after the test
	os.Unsetenv("TMPDIR")
	out, err := Command(t.Context(), "/usr/bin/env").Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(out)), "\n")
	want := []string{"PATH=" + os.Getenv("PATH"), "HOME=/home/x", "LANG=de_DE.UTF-8"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEnded(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	missing := filepath.Join(t.TempDir(), "none")
	for name, test := range map[string]struct {
		ctx  context.Context
		cmd  []string
		want End
	}{
		"done":       {t.Context(), []string{"sh", "-c", "exit 0"}, Done},
		"canceled":   {canceled, []string{"sleep", "9"}, Canceled},
		"killed":     {t.Context(), []string{"sh", "-c", "kill -KILL $$"}, Stopped},
		"terminated": {t.Context(), []string{"sh", "-c", "kill -TERM $$"}, Stopped},
		"crashed":    {t.Context(), []string{"sh", "-c", "kill -SEGV $$"}, Failed},
		"exit 1":     {t.Context(), []string{"sh", "-c", "exit 1"}, Failed},
		"missing":    {t.Context(), []string{missing}, Missing},
	} {
		if got := Ended(test.ctx, Command(test.ctx, test.cmd[0], test.cmd[1:]...).Run()); got != test.want {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
	if _, err := Version(t.Context(), missing, "-version"); err == nil {
		t.Error("a missing program has a version")
	}
}
