package fpcalc

import (
	"context"
	"os/exec"
	"time"
)

// versionWait is how long fpcalc may take to tell its version.
const versionWait = 5 * time.Second

// Version is what fpcalc says of itself. exec.ErrNotFound: it is missing.
func Version(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()

	cmd := exec.CommandContext(ctx, Program, "-version")
	cmd.WaitDelay = stopWait // a child may hold the output open
	out, err := cmd.Output()
	return string(out), err
}
