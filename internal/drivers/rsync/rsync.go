// Package rsync copies a file to another file system with the program rsync.
package rsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Program is the name rsync is found by.
const Program = "rsync"

// errMissing means there is no rsync.
var errMissing = errors.New("rsync is missing")

// stopWait is how long a killed rsync may hold its output open.
const stopWait = time.Second

// options have rsync write straight to the name it is given (else a killed
// one leaves a name of its own behind), keep time and rights, and flush the
// file to the disk.
var options = []string{"--inplace", "--whole-file", "--times", "--perms", "--fsync", "--"}

// Client runs rsync.
type Client struct{ program string }

// New finds the program, a name or a path; it fails when it is not there.
func New(program string) (*Client, error) {
	found, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errMissing, err)
	}
	return &Client{program: found}, nil
}

// Copy copies one plain file to the name to, which must be free. After an
// error half a file may be there.
func (c *Client) Copy(ctx context.Context, from, to string) error {
	// An absolute path is never taken for an option or a host ("host:path").
	from, err := filepath.Abs(from)
	if err != nil {
		return err
	}
	if to, err = filepath.Abs(to); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, c.program, append(options[:len(options):len(options)], from, to)...)
	cmd.WaitDelay = stopWait
	var log bytes.Buffer
	cmd.Stderr = &log

	err = cmd.Run()
	exit := new(exec.ExitError)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &exit):
		return fmt.Errorf("rsync: %w: %s", err, strings.TrimSpace(log.String()))
	}
	return fmt.Errorf("%w: %w", errMissing, err)
}
