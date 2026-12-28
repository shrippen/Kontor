// Package keyfinder tells the musical key of audio files with the program
// keyfinder-cli.
package keyfinder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"

	"kontor/internal/drivers/program"
)

// Program is the name keyfinder-cli is found by.
const Program = "keyfinder-cli"

var (
	// ErrMissing means there is no keyfinder-cli.
	ErrMissing = errors.New("keyfinder-cli is missing")
	// ErrStopped means it was killed: that says nothing about the file.
	ErrStopped = errors.New("keyfinder-cli was stopped")
)

// answer is a key as the program writes it: "A", "Abm".
var answer = regexp.MustCompile(`^([A-G]b?)(m?)\s*$`)

// sharps are the names beets, which tagged the library so far, uses.
var sharps = map[string]string{"Ab": "G#", "Bb": "A#", "Cb": "B", "Db": "C#", "Eb": "D#", "Fb": "E", "Gb": "F#"}

// Sound returns the sound of a file as a small WAV, empty when it cannot be
// decoded. keyfinder-cli holds a whole track in memory (2 GB for 20 minutes of
// CD sound) and does not read every format.
type Sound interface {
	Wave(ctx context.Context, file string) ([]byte, error)
}

// Client runs keyfinder-cli.
type Client struct {
	program string
	sound   Sound
}

// New finds the program, a name or a path; ErrMissing when it is not there.
func New(program string, sound Sound) (*Client, error) {
	found, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return &Client{program: found, sound: sound}, nil
}

// Key tells the key of a file as "G#m"; "" for silence and for a file that
// cannot be decoded.
func (c *Client) Key(ctx context.Context, file string) (string, error) {
	wave, err := c.sound.Wave(ctx, file)
	if err != nil || len(wave) == 0 {
		return "", err
	}
	cmd := program.Command(ctx, c.program, "/dev/stdin")
	cmd.Stdin = bytes.NewReader(wave)
	out, err := cmd.Output()

	switch program.Ended(ctx, err) {
	case program.Canceled:
		return "", ctx.Err()
	case program.Stopped:
		return "", fmt.Errorf("%w: %w", ErrStopped, err)
	case program.Failed:
		return "", nil
	case program.Missing:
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
