package ffmpeg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kontor/internal/drivers/program"
	"kontor/internal/model"
)

const (
	// probeProgram lies next to ffmpeg.
	probeProgram = "ffprobe"
	// frameSamples are the samples of one packet of AAC-LC.
	frameSamples = 1024
	// slackSamples is how far the length of a part may differ from what it
	// says: an encoder adds up to 2112 samples before the sound and fills its
	// last packet with up to 1023. Copying keeps both.
	slackSamples = 4 * frameSamples
	// chapterSlack is the rounding of chapter starts to milliseconds.
	chapterSlack = 2 * time.Millisecond
)

// source is what ffprobe tells about a file and its first sound.
type source struct {
	codec    string
	profile  string
	rate     int
	channels int
	bitRate  int
	packets  int64
	length   time.Duration
}

func (s source) slack() time.Duration { return span(slackSamples, s.rate) }

// packetSamples is how many samples come out of one packet of AAC: HE-AAC
// doubles the rate it is stored with, and ffprobe tells the doubled one.
func (s source) packetSamples() int64 {
	if strings.HasPrefix(s.profile, "HE-AAC") {
		return 2 * frameSamples
	}
	return frameSamples
}

func (s source) lossless() bool {
	switch s.codec {
	case "flac", "alac", "wavpack", "ape", "tta", "wmalossless", "truehd", "mlp":
		return true
	}
	return strings.HasPrefix(s.codec, "pcm_")
}

// report is the answer of ffprobe; it writes most numbers as text.
type report struct {
	Streams []struct {
		Kind     string `json:"codec_type"`
		Codec    string `json:"codec_name"`
		Profile  string `json:"profile"`
		Rate     string `json:"sample_rate"`
		Channels int    `json:"channels"`
		BitRate  string `json:"bit_rate"`
		Packets  string `json:"nb_read_packets"`
		Duration string `json:"duration"`
	} `json:"streams"`
	Chapters []struct {
		Start string `json:"start_time"`
		Tags  struct {
			Title string `json:"title"`
		} `json:"tags"`
	} `json:"chapters"`
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
}

func (c *Client) probe(ctx context.Context, file string, more ...string) (report, error) {
	var out report
	ffprobe, err := exec.LookPath(filepath.Join(filepath.Dir(c.program), probeProgram))
	if err != nil {
		return out, fmt.Errorf("%w: %w", ErrMissing, err)
	}
	args := append([]string{"-v", "error", "-protocol_whitelist", "file", "-of", "json",
		"-show_streams", "-show_format"}, more...)
	cmd := program.Command(ctx, ffprobe, append(args, "file:"+file)...)
	var found bytes.Buffer
	cmd.Stdout = &found

	if log, err := run(ctx, cmd); err != nil {
		return out, fmt.Errorf("%s: %w: %s", file, err, log)
	}
	if err := json.Unmarshal(found.Bytes(), &out); err != nil {
		return out, fmt.Errorf("%s: %w", file, err)
	}
	return out, nil
}

// Chapters reads the chapters of a file; none is no error.
func (c *Client) Chapters(ctx context.Context, file string) ([]model.Chapter, error) {
	found, err := c.probe(ctx, file, "-show_chapters")
	if err != nil {
		return nil, err
	}
	var out []model.Chapter
	for _, chapter := range found.Chapters {
		out = append(out, model.Chapter{Start: duration(chapter.Start), Title: chapter.Tags.Title})
	}
	return out, nil
}

func (c *Client) probeAll(ctx context.Context, parts []Part) ([]source, error) {
	out := make([]source, 0, len(parts))
	for _, part := range parts {
		found, err := c.probe(ctx, part.File, "-count_packets")
		if err != nil {
			return nil, err
		}
		s, ok := firstSound(found)
		if !ok {
			return nil, fmt.Errorf("%s: %w: no sound", part.File, errDecode)
		}
		out = append(out, s)
	}
	return out, nil
}

// firstSound reads the first audio stream; false without a usable one.
func firstSound(found report) (source, bool) {
	for _, stream := range found.Streams {
		if stream.Kind != "audio" {
			continue
		}
		out := source{codec: stream.Codec, profile: stream.Profile, channels: stream.Channels}
		out.rate, _ = strconv.Atoi(stream.Rate)
		out.packets, _ = strconv.ParseInt(stream.Packets, 10, 64)
		out.bitRate, _ = strconv.Atoi(stream.BitRate)
		if out.bitRate == 0 {
			out.bitRate, _ = strconv.Atoi(found.Format.BitRate)
		}
		if out.rate <= 0 || out.channels <= 0 {
			return out, false
		}
		out.length = duration(stream.Duration)
		if out.length == 0 {
			out.length = duration(found.Format.Duration)
		}
		// Bare AAC has no length; ffprobe guesses it from the bit rate.
		if found.Format.Name == "aac" {
			out.length = span(out.packets*out.packetSamples(), out.rate)
		}
		return out, out.length > 0
	}
	return source{}, false
}

// duration reads seconds, e.g. "1.500000"; 0 for none.
func duration(text string) time.Duration {
	seconds, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

// verify checks the m4b: its length, its chapters, one sound, and that it
// decodes to the end.
func (c *Client) verify(ctx context.Context, file string, want book) error {
	found, err := c.probe(ctx, file, "-show_chapters")
	if err != nil {
		return err
	}
	if err := compare(found, want); err != nil {
		return fmt.Errorf("the m4b is wrong: %w", err)
	}
	return c.read(ctx, file, nil, "-f", "null")
}

func compare(found report, want book) error {
	sounds := 0
	for _, stream := range found.Streams {
		if stream.Kind == "audio" {
			sounds++
		}
	}
	if sounds != 1 {
		return fmt.Errorf("%d audio streams", sounds)
	}
	if got := duration(found.Format.Duration); (got - want.length).Abs() > want.slack {
		return fmt.Errorf("%s long, the files %s", got, want.length)
	}
	if len(found.Chapters) != len(want.chapters) {
		return fmt.Errorf("%d chapters, not %d", len(found.Chapters), len(want.chapters))
	}
	for i, chapter := range found.Chapters {
		if (duration(chapter.Start) - want.chapters[i].Start).Abs() > chapterSlack {
			return errors.New("chapter " + strconv.Itoa(i+1) + " starts at " + chapter.Start)
		}
	}
	return nil
}
