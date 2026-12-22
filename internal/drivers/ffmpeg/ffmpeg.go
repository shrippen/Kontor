// Package ffmpeg measures audio files with the program ffmpeg: it decodes
// one once and tells its loudness and what it could not decode.
package ffmpeg

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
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

var errOutput = errors.New("ffmpeg told no loudness")

const (
	// absoluteGate is the loudness EBU R 128 takes as silence, in LUFS.
	absoluteGate = -70.0
	// longestMessage is how much of an error of ffmpeg is kept, in letters.
	longestMessage = 160
	// notTaken is what ffmpeg says of a packet the decoder refuses; for an
	// MP3 noHeader may come before it.
	noHeader = "Header missing"
	notTaken = "Error submitting packet to decoder"
	// estimated is said when the length is only a guess from the bitrate.
	estimated = "Estimating duration from bitrate"
	// shortBy is how many seconds the sound may end before the length the
	// file names.
	shortBy = 1.0
	// stopWait is how long a killed ffmpeg may hold its output open.
	stopWait = time.Second
)

// Lines of stderr with -loglevel level+info, e.g.
//
//	[flac @ 0x55] [error] invalid residual
//	[Parsed_ebur128_0 @ 0x7f] [info] t: 0.4  TARGET:-23 LUFS  M: -21.1 ...
//	[Parsed_ebur128_0 @ 0x7f] [info] Summary:
//	    I:         -21.1 LUFS        (the summary has no prefix)
//
// What a file's tags hold comes after "[info]" and fits none of these.
var (
	errorLine = regexp.MustCompile(`^(?:\[[^\]]* @ [^\]]*\] )*\[(?:error|fatal|panic)\] (.*)`)
	// decodeLine comes once the file is open and its sound is to be decoded.
	decodeLine = regexp.MustCompile(`^\[info\] Stream mapping:$`)
	// strayLine is of the MP3 decoder: a packet that is no sound.
	strayLine   = regexp.MustCompile(`\[dec:mp3\w* @ [^\]]*\] \[error\] ` + notTaken)
	guessLine   = regexp.MustCompile(`^(?:\[[^\]]* @ [^\]]*\] )*\[warning\] ` + estimated)
	lengthLine  = regexp.MustCompile(`^\[info\]   Duration: (\d+):(\d+):([\d.]+),`)
	blockLine   = regexp.MustCompile(`^\[Parsed_ebur128[^\]]*\] \[info\] t: *([\d.]+) .*? M: *([-.\dinf]+)`)
	summaryLine = regexp.MustCompile(`^\[Parsed_ebur128[^\]]*\] \[info\] Summary:`)
	valueLine   = regexp.MustCompile(`^ +(I|Threshold|Peak): +([-.\dinf]+) (?:LUFS|dBFS)`)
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
// does not decode is no error: Damage tells why.
func (c *Client) Measure(ctx context.Context, file string) (model.Loudness, error) {
	// "file:" keeps a name from being read as an option or an address; the
	// whitelist keeps a playlist posing as audio off the network.
	cmd := exec.CommandContext(ctx, c.program, "-nostdin", "-hide_banner", "-nostats", "-loglevel", "level+info",
		"-protocol_whitelist", "file", "-i", "file:"+file, "-map", "0:a:0", "-af", "ebur128=peak=true", "-f", "null", "-")
	cmd.WaitDelay = stopWait
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return model.Loudness{}, err
	}
	if err := cmd.Start(); err != nil {
		return model.Loudness{}, fmt.Errorf("%w: %w", ErrMissing, err)
	}

	told, readErr := read(stderr)
	err = cmd.Wait()
	if ctx.Err() != nil {
		return model.Loudness{}, ctx.Err()
	}
	if readErr != nil {
		return model.Loudness{}, readErr
	}
	return told.result(err)
}

// report is what the output of one run says.
type report struct {
	opening   string // the first error before anything is decoded
	decoding  bool   // the file is open
	damage    string
	stray     int       // packets of an MP3 that are no sound
	length    float64   // as the file names it, in seconds; 0: not known
	guessed   bool      // length is only an estimate
	end       float64   // of the last block, in seconds
	momentary []float64 // the loudness of each block of 400 ms
	summary   bool
	values    map[string]float64 // of the summary: I, Threshold, Peak
}

func read(output io.Reader) (report, error) {
	out := report{values: map[string]float64{}}
	lines := bufio.NewReader(output)
	for {
		line, err := lines.ReadString('\n')
		out.take(strings.TrimRight(line, "\r\n"))
		if errors.Is(err, io.EOF) {
			out.judge()
			return out, nil
		}
		if err != nil {
			return out, err
		}
	}
}

func (r *report) take(line string) {
	if found := errorLine.FindStringSubmatch(line); found != nil {
		r.complain(line, found[1])
		return
	}
	if decodeLine.MatchString(line) {
		r.decoding = true
		return
	}
	if found := blockLine.FindStringSubmatch(line); found != nil {
		r.end = number(found[1])
		if value, err := strconv.ParseFloat(found[2], 64); err == nil {
			r.momentary = append(r.momentary, value)
		}
		return
	}
	if found := lengthLine.FindStringSubmatch(line); found != nil {
		r.length = number(found[1])*3600 + number(found[2])*60 + number(found[3])
		return
	}
	if guessLine.MatchString(line) {
		r.guessed = true
		return
	}
	if summaryLine.MatchString(line) {
		r.summary = true
		return
	}

	// The first of each: the loudness range has a threshold of its own.
	found := valueLine.FindStringSubmatch(line)
	if !r.summary || found == nil {
		return
	}
	if _, there := r.values[found[1]]; there {
		return
	}
	if value, err := strconv.ParseFloat(found[2], 64); err == nil {
		r.values[found[1]] = value
	}
}

// complain takes a line with an error of ffmpeg. While it opens the file it
// reads the cover too, and a broken one is no damage of the sound: such an
// error counts only if the run fails (result).
func (r *report) complain(line, message string) {
	switch {
	case !r.decoding:
		r.opening = cmp.Or(r.opening, shorten(message))
	case message == noHeader:
	case strayLine.MatchString(line):
		r.stray++
	case r.damage == "":
		r.damage = shorten(message)
	}
}

// judge settles the damage once all is read. One stray packet is what other
// programs wrote behind the sound of an MP3, e.g. a Lyrics3 tag or zeros;
// several are garbage within. ffmpeg does not tell that a file was cut short.
func (r *report) judge() {
	switch {
	case r.damage != "":
	case r.stray > 1:
		r.damage = noHeader
	case !r.guessed && r.end > 0 && r.end < r.length-shortBy:
		r.damage = fmt.Sprintf("ends after %.1f of %.1f seconds", r.end, r.length)
	}
}

func number(text string) float64 {
	value, _ := strconv.ParseFloat(text, 64)
	return value
}

// result judges a run that ended with err. A run that was killed from
// outside, e.g. because memory ran out, says nothing about the file.
func (r report) result(err error) (model.Loudness, error) {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM) {
			return model.Loudness{}, fmt.Errorf("%w: %w", ErrStopped, err)
		}
		if exit.Exited() {
			r.damage = cmp.Or(r.damage, r.opening)
		}
	}
	if err != nil && (exit == nil || r.damage == "") {
		return model.Loudness{}, fmt.Errorf("ffmpeg: %w", err)
	}
	if r.damage != "" {
		return model.Loudness{Damage: r.damage}, nil
	}

	lufs, hasLoudness := r.values["I"]
	peak, hasPeak := r.values["Peak"]
	if !hasLoudness || !hasPeak {
		return model.Loudness{}, errOutput
	}
	out := model.Loudness{LUFS: lufs, Peak: math.Pow(10, peak/20)}
	if lufs <= absoluteGate {
		return out, nil
	}
	for _, block := range r.momentary {
		if block >= r.values["Threshold"] {
			out.Blocks++
		}
	}
	return out, nil
}

func shorten(message string) string {
	letters := []rune(message)
	return string(letters[:min(len(letters), longestMessage)])
}
