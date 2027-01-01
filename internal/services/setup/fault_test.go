package setup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/settings"
)

// A fault of the settings comes through what the service wraps it in.
func TestFaultPasses(t *testing.T) {
	b := newBench(t, "")
	var fault *settings.Fault
	if err := b.stage("sure", "12"); !errors.Is(err, ErrRefused) || !errors.As(err, &fault) {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(b.Dir, settings.FileName), []byte("sure: 12\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Fitted(); !errors.Is(err, ErrBroken) || !errors.As(err, &fault) {
		t.Fatal(err)
	}
}
