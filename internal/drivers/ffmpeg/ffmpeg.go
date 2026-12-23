// Package ffmpeg works on audio files with the program ffmpeg: it measures
// their loudness and tempo, joins the files of a book into one, and reads the
// chapters of a book.
package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"kontor/internal/model"
)

// Program is the name ffmpeg is found by.
const Program = "ffmpeg"

// ErrMissing means there is no ffmpeg.
var ErrMissing = errors.New("ffmpeg is missing")

// ErrStopped means ffmpeg was killed: that says nothing about the file.
var ErrStopped = errors.New("ffmpeg was stopped")

// errDecode means ffmpeg cannot decode the file.
var errDecode = errors.New("ffmpeg cannot decode the file")

const (
	// absoluteGate is the loudness EBU R 128 takes as silence, in LUFS.
	absoluteGate = -70.0
	// stopWait is how long a killed ffmpeg may hold its output open.
	stopWait = time.Second
	// measuring has the filter write the values of each frame to stdout, not
	// into the log: there a message of another thread can land in a line.
	measuring = "ebur128=peak=true:framelog=quiet:metadata=1,ametadata=mode=print:key=lavfi.r128.M:file=-"
)

// The log ends with a summary, the values are a line for each frame:
//
//	[Parsed_ebur128_0 @ 0x7f] [info] Summary:
//	    I:         -21.1 LUFS        (the summary has no prefix)
//	    Threshold: -31.1 LUFS
//	    Peak:      -18.1 dBFS
//
//	lavfi.r128.M=-21.070             (of the 400 ms that end here)
var (
	summaryLine = regexp.MustCompile(`^\[Parsed_ebur128[^\]]*\] \[info\] Summary:`)
	totalLine   = regexp.MustCompile(`^ +(I|Threshold|Peak): +([-.\dinf]+) (?:LUFS|dBFS)`)
	blockLine   = regexp.MustCompile(`^lavfi\.r128\.M=(\S+)`)
)

// Client runs ffmpeg.
type Client struct{ program string }

// New finds the program, a name or a path; ErrMissing when it is not there.
func New(program string) (*Client, error) {
	found, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return &Client{program: found}, nil
}

// Measure decodes the sound of a file once, writing nothing. A file that
// ffmpeg cannot decode is no error: its loudness is Unknown.
func (c *Client) Measure(ctx context.Context, file string) (model.Loudness, error) {
	// "file:" keeps a name from being read as an option or an address; the
	// whitelist keeps a playlist posing as audio off the network.
	cmd := exec.CommandContext(ctx, c.program, "-nostdin", "-hide_banner", "-nostats", "-loglevel", "level+info",
		"-protocol_whitelist", "file", "-i", "file:"+file, "-map", "0:a:0", "-af", measuring, "-f", "null", "-")
	cmd.WaitDelay = stopWait
	var log, blocks bytes.Buffer
	cmd.Stderr, cmd.Stdout = &log, &blocks

	err := failure(ctx, cmd.Run())
	if errors.Is(err, errDecode) {
		return model.Loudness{Unknown: true}, nil
	}
	if err != nil {
		return model.Loudness{}, err
	}
	return loudness(log.String(), blocks.String()), nil
}

// failure says what the end of a run means: errDecode is about the file.
func failure(ctx context.Context, err error) error {
	exit := new(exec.ExitError)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &exit) && killed(exit):
		return fmt.Errorf("%w: %w", ErrStopped, err)
	case errors.As(err, &exit):
		return errDecode
	}
	return fmt.Errorf("%w: %w", ErrMissing, err)
}

// killed says whether a run was ended from outside, e.g. because memory ran
// out. A crash may come from the file.
func killed(exit *exec.ExitError) bool {
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM)
}

// loudness reads the summary of the log and weighs it by the blocks above
// the threshold.
func loudness(log, blocks string) model.Loudness {
	total := totals(log)
	lufs, hasLoudness := total["I"]
	peak, hasPeak := total["Peak"]
	if !hasLoudness || !hasPeak {
		return model.Loudness{Unknown: true}
	}

	out := model.Loudness{LUFS: lufs, Peak: math.Pow(10, peak/20)}
	if lufs <= absoluteGate {
		return out
	}
	for line := range strings.Lines(blocks) {
		found := blockLine.FindStringSubmatch(line)
		if found == nil {
			continue
		}
		if block, err := strconv.ParseFloat(found[1], 64); err == nil && block >= total["Threshold"] {
			out.Blocks++
		}
	}
	return out
}

// totals are the values of the summary by name, the first of each: the
// loudness range has a threshold of its own.
func totals(log string) map[string]float64 {
	out := map[string]float64{}
	summary := false
	for line := range strings.Lines(log) {
		if summaryLine.MatchString(line) {
			summary = true
			continue
		}
		found := totalLine.FindStringSubmatch(line)
		if !summary || found == nil {
			continue
		}
		if _, there := out[found[1]]; there {
			continue
		}
		if value, err := strconv.ParseFloat(found[2], 64); err == nil {
			out[found[1]] = value
		}
	}
	return out
}
