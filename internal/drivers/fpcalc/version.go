package fpcalc

import (
	"context"
	"os/exec"
)

// Version is what fpcalc says of itself; an error: it is missing or does not run.
func Version(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, Program, "-version").Output()
	return string(out), err
}
