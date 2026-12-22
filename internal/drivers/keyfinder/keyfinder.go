// Package keyfinder tells the musical key of audio files with the program
// keyfinder-cli.
package keyfinder

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"syscall"
	"time"
)

// Program is the name keyfinder-cli is found by.
const Program = "keyfinder-cli"

var (
	// ErrMissing means there is no keyfinder-cli.
	ErrMissing = errors.New("keyfinder-cli is missing")
	// ErrStopped means it was killed: that says nothing about the file.
	ErrStopped = errors.New("keyfinder-cli was stopped")
)

// stopWait is how long a killed program may hold its output open.
const stopWait = time.Second

// answer is a key as the program writes it: "A", "Abm".
var answer = regexp.MustCompile(`^([A-G]b?)(m?)\s*$`)

// sharps are the names beets, which tagged the library so far, uses.
var sharps = map[string]string{"Ab": "G#", "Bb": "A#", "Cb": "B", "Db": "C#", "Eb": "D#", "Fb": "E", "Gb": "F#"}

// Client runs keyfinder-cli.
type Client struct{ program string }

// New finds the program, a name or a path; ErrMissing when it is not there.
func New(program string) (*Client, error) {
	found, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return &Client{program: found}, nil
}

// Key tells the key of a file, by its whole path, as "G#m"; "" for silence
// and for a file that cannot be decoded.
func (c *Client) Key(ctx context.Context, file string) (string, error) {
	cmd := exec.CommandContext(ctx, c.program, file)
	cmd.WaitDelay = stopWait
	out, err := cmd.Output()

	exit := new(exec.ExitError)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.As(err, &exit) && killed(exit):
		return "", fmt.Errorf("%w: %w", ErrStopped, err)
	case errors.As(err, &exit):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrMissing, err)
	}

	found := answer.FindSubmatch(out)
	if found == nil {
		return "", nil
	}
	note := string(found[1])
	if sharp, flat := sharps[note]; flat {
		note = sharp
	}
	return note + string(found[2]), nil
}

// killed says whether a run was ended from outside.
func killed(exit *exec.ExitError) bool {
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM)
}
