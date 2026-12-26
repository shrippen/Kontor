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
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	// rawSeconds is how much of the start of a file Raw listens to: enough to
	// tell one recording from another, and about 2 KB to keep.
	rawSeconds = 30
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
	return run(ctx, c, file, read, "-json")
}

// Raw is the fingerprint of the first 30 seconds as numbers, one per 0.12 s
// or so, to compare two files on this machine; none for a file that cannot be
// decoded. One that cannot be opened is an error.
func (c *Client) Raw(ctx context.Context, file string) ([]uint32, time.Duration, error) {
	opened, err := os.Open(file)
	if err != nil {
		return nil, 0, err
	}
	opened.Close()
	return run(ctx, c, file, readRaw, "-raw", "-json", "-length", strconv.Itoa(rawSeconds))
}

// run calls fpcalc with the switches on a file and has its output read.
func run[T any](ctx context.Context, c *Client, file string, read func([]byte) (T, time.Duration, error), switches ...string) (T, time.Duration, error) {
	var none T
	// An absolute path is never taken for a switch, "-" or a protocol.
	abs, err := filepath.Abs(file)
	if err != nil {
		return none, 0, err
	}
	out := &capped{}
	cmd := exec.CommandContext(ctx, c.program, append(switches, abs)...)
	cmd.Stdout = out
	cmd.WaitDelay = stopWait
	err = cmd.Run()

	exit := new(exec.ExitError)
	switch {
	case ctx.Err() != nil:
		return none, 0, ctx.Err()
	case errors.As(err, &exit) && killed(exit):
		return none, 0, fmt.Errorf("%w: %w", ErrStopped, err)
	case errors.As(err, &exit):
		// A damaged file may still give a fingerprint of what can be read.
		if print, length, err := read(out.Bytes()); err == nil {
			return print, length, nil
		}
		return none, 0, nil
	case err != nil:
		return none, 0, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return read(out.Bytes())
}

// readRaw takes e.g. {"duration": 215.3, "fingerprint": [2914, 718]} apart.
// The numbers are 32 bits, written with or without a sign.
func readRaw(out []byte) ([]uint32, time.Duration, error) {
	if len(out) > maxOutput {
		return nil, 0, fmt.Errorf("fpcalc: output over %d bytes", maxOutput)
	}
	var answer struct {
		Duration    float64 `json:"duration"`
		Fingerprint []int64 `json:"fingerprint"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return nil, 0, fmt.Errorf("fpcalc: %w", err)
	}
	items := make([]uint32, len(answer.Fingerprint))
	for i, value := range answer.Fingerprint {
		items[i] = uint32(value)
	}
	return items, time.Duration(answer.Duration * float64(time.Second)), nil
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
