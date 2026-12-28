package fpcalc

import (
	"context"

	"kontor/internal/drivers/program"
)

// Version is what fpcalc says of itself. exec.ErrNotFound: it is missing.
func Version(ctx context.Context) (string, error) { return program.Version(ctx, Program, "-version") }
