package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"kontor/internal/drivers/program"
)

const (
	// smallRate is enough to tell tempo and key, in Hz.
	smallRate = 11025
	// waveLongest is how much of a file Wave returns: 26 MB.
	waveLongest = 20 * time.Minute
)

// Wave returns the first 20 minutes of a file as a small mono WAV, for a
// program that would hold all of a long file in memory or cannot read its
// format; nil when ffmpeg cannot decode it.
func (c *Client) Wave(ctx context.Context, file string) ([]byte, error) {
	return c.small(ctx, file, "wav", 0, waveLongest)
}

// Decode decodes the first sound of a file to its end and returns how long it
// lasts, by the samples that came out. 0 without an error means ffmpeg
// complained: the file is damaged, cut off or none it can read. Damage that
// ffmpeg passes over in silence, as in some FLAC, shows in the length alone.
func (c *Client) Decode(ctx context.Context, file string) (time.Duration, error) {
	const sampleSize = 2 // of one channel of s16le
	count := &counter{to: io.Discard, frame: sampleSize, rate: smallRate, progress: func(time.Duration) {}}

	err := c.read(ctx, file, count, "-ac", "1", "-ar", strconv.Itoa(smallRate), "-f", "s16le")
	if errors.Is(err, ErrDecode) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return span(count.bytes/count.frame, count.rate), nil
}

// small decodes a part of a file to mono at smallRate; nil when ffmpeg
// cannot.
func (c *Client) small(ctx context.Context, file, format string, start, length time.Duration) ([]byte, error) {
	out, err := c.mono(ctx, file, start, length, smallRate, "-c:a", "pcm_s16le", "-f", format)
	if errors.Is(err, ErrDecode) {
		return nil, nil
	}
	return out, err
}

// mono decodes a part of a file to one channel at this rate, written as the
// output switches say.
func (c *Client) mono(ctx context.Context, file string, start, length time.Duration, rate int, output ...string) ([]byte, error) {
	part := []string{"-ss", seconds(start), "-t", seconds(length)}
	return c.part(ctx, file, part, rate, 1, output...)
}

// part decodes what the switches before the input name to this rate and number
// of channels, written as the output switches say.
func (c *Client) part(ctx context.Context, file string, part []string, rate, channels int, output ...string) ([]byte, error) {
	var out bytes.Buffer
	if err := c.stream(ctx, file, part, rate, channels, &out, output...); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// stream is part, written to out as it is decoded.
func (c *Client) stream(ctx context.Context, file string, part []string, rate, channels int, out io.Writer, output ...string) error {
	args := append([]string{"-nostdin", "-loglevel", "error", "-protocol_whitelist", "file"}, part...)
	args = append(args, "-i", "file:"+file, "-map", "0:a:0", "-ac", strconv.Itoa(channels), "-ar", strconv.Itoa(rate))
	cmd := program.Command(ctx, c.program, append(append(args, output...), "-")...)
	cmd.Stdout = out
	return failure(ctx, cmd.Run())
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.3f", d.Seconds()) }
