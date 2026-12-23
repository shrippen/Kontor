package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"time"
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

// small decodes a part of a file to mono at smallRate; nil when ffmpeg
// cannot.
func (c *Client) small(ctx context.Context, file, format string, start, length time.Duration) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.program, "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file",
		"-ss", seconds(start), "-t", seconds(length), "-i", "file:"+file,
		"-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(smallRate), "-c:a", "pcm_s16le", "-f", format, "-")
	cmd.WaitDelay = stopWait
	var out bytes.Buffer
	cmd.Stdout = &out

	err := failure(ctx, cmd.Run())
	if errors.Is(err, errDecode) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.3f", d.Seconds()) }
