package ffmpeg

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

const (
	// endSought is where before the end ffmpeg jumps in. It only guesses the
	// length of an MP3 without a frame count, so more is read than is heard.
	endSought = time.Second
	// endHeard is the last moment of a file.
	endHeard = 200 * time.Millisecond
	// endChannels are not mixed into one: those out of phase would be silent.
	endChannels = 2
)

// EndLevel is how loud the last moment of a file is, in dBFS: 0 is full
// scale, digital silence -200. Only the end is decoded.
func (c *Client) EndLevel(ctx context.Context, file string) (float64, error) {
	jump := []string{"-sseof", "-" + seconds(endSought)}
	data, err := c.part(ctx, file, jump, smallRate, endChannels, "-c:a", "pcm_f32le", "-f", "f32le")
	if err != nil {
		return 0, err
	}
	heard := endChannels * floatBytes * int(endHeard.Seconds()*smallRate)
	data = data[max(0, len(data)-heard):]
	if len(data) < floatBytes {
		return 0, fmt.Errorf("%w: no sound at the end", errDecode)
	}

	square, samples := 0.0, len(data)/floatBytes
	for i := range samples {
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(data[floatBytes*i:])))
		square += v * v
	}
	return 10 * math.Log10(square/float64(samples)+noPower), nil
}
