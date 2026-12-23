// Package fpcalc takes the acoustic fingerprint of audio files with the
// program fpcalc of Chromaprint.
package fpcalc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Program is the name fpcalc is found by.
const Program = "fpcalc"

var (
	// ErrMissing means there is no fpcalc.
	ErrMissing = errors.New("fpcalc is missing")
	// ErrStopped means it was killed: that says nothing about the file.
	ErrStopped = errors.New("fpcalc was stopped")
)

const (
	// stopWait is how long a killed program may hold its output open.
	stopWait = time.Second
	// maxOutput is the longest output read, in bytes; a fingerprint of the
	// two minutes fpcalc listens to has a few thousand.
	maxOutput = 1 << 20
)

// Client runs fpcalc.
type Client struct{ program string }

// New finds the program, a name or a path; ErrMissing when it is not there.
func New(program string) (*Client, error) {
	found, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return &Client{program: found}, nil
}

// Print returns the fingerprint of a file and how long the file plays; ""
// for one that cannot be decoded.
func (c *Client) Print(ctx context.Context, file string) (string, time.Duration, error) {
	// An absolute path is never taken for a switch, "-" or a protocol.
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", 0, err
	}
	out := &capped{}
	cmd := exec.CommandContext(ctx, c.program, "-json", abs)
	cmd.Stdout = out
	cmd.WaitDelay = stopWait
	err = cmd.Run()

	exit := new(exec.ExitError)
	switch {
	case ctx.Err() != nil:
		return "", 0, ctx.Err()
	case errors.As(err, &exit) && killed(exit):
		return "", 0, fmt.Errorf("%w: %w", ErrStopped, err)
	case errors.As(err, &exit):
		// A damaged file may still give a fingerprint of what can be read.
		if print, length, err := read(out.Bytes()); err == nil {
			return print, length, nil
		}
		return "", 0, nil
	case err != nil:
		return "", 0, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return read(out.Bytes())
}

// read takes e.g. {"duration": 215.3, "fingerprint": "AQAD..."} apart.
func read(out []byte) (string, time.Duration, error) {
	if len(out) > maxOutput {
		return "", 0, fmt.Errorf("fpcalc: output over %d bytes", maxOutput)
	}
	var answer struct {
		Duration    float64 `json:"duration"`
		Fingerprint string  `json:"fingerprint"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return "", 0, fmt.Errorf("fpcalc: %w", err)
	}
	return answer.Fingerprint, time.Duration(answer.Duration * float64(time.Second)), nil
}

// capped keeps the output up to one byte over maxOutput and drops the rest,
// so read can tell that it was too long.
type capped struct{ bytes.Buffer }

func (c *capped) Write(data []byte) (int, error) {
	room := max(maxOutput+1-c.Len(), 0)
	c.Buffer.Write(data[:min(room, len(data))])
	return len(data), nil
}

// ReadFrom hides the one of bytes.Buffer, which would pass Write by.
func (c *capped) ReadFrom(from io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{c}, from)
}

// killed says whether a run was ended from outside.
func killed(exit *exec.ExitError) bool {
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM)
}
