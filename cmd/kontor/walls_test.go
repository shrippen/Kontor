package main

import (
	"os"
	"testing"

	"kontor/internal/drivers/plugin"

	"golang.org/x/sys/unix"
)

// The tests run as the program does: sealed, so that the programs it starts
// (ffmpeg, fpcalc, rsync, plugins) are tried that way.
func TestMain(m *testing.M) {
	plugin.Confine()
	if err := seal(); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestSealed(t *testing.T) {
	dumpable, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	if err != nil || dumpable != 0 {
		t.Errorf("dumpable %d, %v", dumpable, err)
	}
}
