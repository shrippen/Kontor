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
// scale, digital silence -200. Only the end is decoded, unless ffmpeg does not
// find it: then all of the file is.
func (c *Client) EndLevel(ctx context.Context, file string) (float64, error) {
	data, err := c.last(ctx, file, "-sseof", "-"+seconds(endSought))
	// Of a VBR MP3 without a frame count ffmpeg may guess far too long: the
	// jump then lands behind the file and gives nothing.
	if err == nil && len(data) < floatBytes {
		data, err = c.last(ctx, file)
	}
	if err != nil {
		return 0, err
	}
	if len(data) < floatBytes {
		return 0, fmt.Errorf("%w: no sound at the end", ErrDecode)
	}

	square, samples := 0.0, len(data)/floatBytes
	for i := range samples {
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(data[floatBytes*i:])))
		square += v * v
	}
	return 10 * math.Log10(square/float64(samples)+noPower), nil
}

// last decodes what the switches before the input name and keeps the last
// moment of it.
func (c *Client) last(ctx context.Context, file string, part ...string) ([]byte, error) {
	out := &tail{size: endChannels * floatBytes * int(endHeard.Seconds()*smallRate)}
	err := c.stream(ctx, file, part, smallRate, endChannels, out, "-c:a", "pcm_f32le", "-f", "f32le")
	return out.end(), err
}

// tail keeps the end of what is written to it, so that a long file does not
// fill the memory.
type tail struct {
	data []byte
	size int
}

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	// Moved to the front only now and then, not at every write.
	if len(t.data) > 2*t.size {
		t.data = append(t.data[:0], t.end()...)
	}
	return len(p), nil
}

// end is the last size bytes, or all there are.
func (t *tail) end() []byte { return t.data[max(0, len(t.data)-t.size):] }
