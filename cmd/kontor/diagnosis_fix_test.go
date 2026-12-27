package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A program that hangs, or leaves its output open, costs only its own version:
// the others are still asked.
func TestDiagnosisHangingPrograms(t *testing.T) {
	config(t, testkit.Folders(t), true)
	a := opened(t)

	bin := t.TempDir()
	for name, script := range map[string]string{
		"ffmpeg": "exec /bin/sleep 60",
		"fpcalc": "/bin/sleep 60 &\necho 'fpcalc version 1.2.3'",
		"rsync":  "echo 'rsync  version 3.2.7  protocol version 31'",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)

	a.askMachine(t.Context())
	text, err := a.health.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ffmpeg: no answer", "fpcalc: 1.2.3", "rsync: 3.2.7", "keyfinder-cli: missing"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

// The note of a change a restored copy left at work is Kontor's own words.
func TestDiagnosisTellsRestored(t *testing.T) {
	config(t, testkit.Folders(t), true)
	a := opened(t)
	if _, err := a.db.Exec(`INSERT INTO changes (kind, title, folder, state, note, created)
		VALUES ('import', 't', 'f', 'stuck', ?, 0)`, model.NoteRestored); err != nil {
		t.Fatal(err)
	}

	text, err := a.health.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "error: "+model.NoteRestored) {
		t.Errorf("not told:\n%s", text)
	}
}
