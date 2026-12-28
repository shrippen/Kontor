package rsync

import (
	"context"

	"kontor/internal/drivers/program"
)

// Version is what rsync says of itself. exec.ErrNotFound: it is missing.
func Version(ctx context.Context) (string, error) { return program.Version(ctx, Program, "--version") }
