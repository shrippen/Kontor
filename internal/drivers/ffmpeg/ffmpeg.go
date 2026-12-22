// Package ffmpeg measures audio files with the program ffmpeg: it decodes
// one once and tells its loudness and what it could not decode.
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

var errOutput = errors.New("ffmpeg told no loudness")

const (
	// absoluteGate is the loudness EBU R 128 takes as silence, in LUFS;
	// blocks relativeGate below the mean of the others do not count.
	absoluteGate = -70.0
	relativeGate = -10.0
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
	// step is how many seconds a frame of the filter lasts.
	step = 0.1
	// stopWait is how long a killed ffmpeg may hold its output open.
	stopWait = time.Second
	// values makes the filter write its values to stdout, not into the log:
	// there an error of another thread can land in the middle of a line.
	values = "ebur128=peak=true:framelog=quiet:metadata=1,ametadata=mode=print:file=-"
)

// Lines of stderr with -loglevel level+..., e.g.
//
//	[flac @ 0x55] [error] invalid residual
//	[info]   Duration: 00:00:10.00, start: 0.000000, bitrate: 1026 kb/s
//
// What a file's tags hold comes after "[info]" and fits none of these.
var (
	errorLine = regexp.MustCompile(`^(?:\[[^\]]* @ [^\]]*\] )*\[(?:error|fatal|panic)\] (.*)`)
	// besideLine is about what lies beside the sound and is read too: the
	// cover (of a decoder of pictures, or of the block that holds it) or
	// the text of a tag. Broken, it is no damage of the sound.
	besideLine = regexp.MustCompile(`^\[(?:a?png|mjpegb?|jpeg2000|jpegls|libjxl\w*|webp\w*|vp8|gif|w?bmp|tiff|pbm|qoi|(?:lib)?\w*av1\w*) @ |(?i:\battached picture\b|\binvalid picture type\b|\bincorrect BOM value\b|\berror reading frame \w+, skipped)`)
	// strayLine is of the MP3 decoder: a packet that is no sound.
	strayLine  = regexp.MustCompile(`\[dec:mp3\w* @ [^\]]*\] \[error\] ` + notTaken)
	guessLine  = regexp.MustCompile(`^(?:\[[^\]]* @ [^\]]*\] )*\[warning\] ` + estimated)
	lengthLine = regexp.MustCompile(`^\[info\]   Duration: (\d+):(\d+):([\d.]+),`)
)

// Lines of the values, for each frame, e.g.
//
//	frame:3    pts:13230   pts_time:0.3
//	lavfi.r128.M=-21.510                 (of the 400 ms that end here)
//	lavfi.r128.I=-21.510                 (of all so far)
//	lavfi.r128.true_peaks_ch0=0.119      (of all so far, 1 is full scale)
var (
	frameLine = regexp.MustCompile(`^frame:\d+ +pts:\S+ +pts_time:([\d.]+)`)
	valueLine = regexp.MustCompile(`^lavfi\.r128\.(M|I|true_peaks_ch\d+)=(\S+)`)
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
//
//	open the file      log at "info"     -> its length
//	decode the sound   log at "error"    -> damage
//	                   stdout            -> loudness
func (c *Client) Measure(ctx context.Context, file string) (model.Loudness, error) {
	var out report

	// Without an output ffmpeg always ends with an error; one that matters
	// comes again below.
	err := c.run(ctx, file, "level+info", nil, out.opened, nil)
	if err = outside(ctx, err); err != nil {
		return model.Loudness{}, err
	}

	err = c.run(ctx, file, "level+error", []string{"-map", "0:a:0", "-af", values, "-f", "null", "-"}, out.complain, out.value)
	if stopped := outside(ctx, err); stopped != nil {
		return model.Loudness{}, stopped
	}
	return out.result(err)
}

// run starts ffmpeg on a file and hands on each line it logs and prints.
func (c *Client) run(ctx context.Context, file, level string, output []string, logged, printed func(string)) error {
	// "file:" keeps a name from being read as an option or an address; the
	// whitelist keeps a playlist posing as audio off the network.
	args := append([]string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", level,
		"-protocol_whitelist", "file", "-i", "file:" + file}, output...)
	cmd := exec.CommandContext(ctx, c.program, args...)
	cmd.WaitDelay = stopWait

	stderr, stdout := &lines{take: logged}, &lines{take: printed}
	cmd.Stderr = stderr
	if printed != nil {
		cmd.Stdout = stdout
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %w", ErrMissing, err)
	}
	err := cmd.Wait()
	stderr.end()
	stdout.end()
	return err
}

// lines is a writer that hands on whole lines.
type lines struct {
	take func(string)
	rest []byte
}

func (l *lines) Write(data []byte) (int, error) {
	l.rest = append(l.rest, data...)
	for {
		line, after, found := bytes.Cut(l.rest, []byte("\n"))
		if !found {
			return len(data), nil
		}
		l.take(strings.TrimRight(string(line), "\r"))
		l.rest = after
	}
}

// end hands on a last line without an end.
func (l *lines) end() {
	if len(l.rest) > 0 {
		l.take(string(l.rest))
	}
}

// outside is the part of a failure that says nothing about the file: the
// caller gave up, ffmpeg is not there, or it was killed, e.g. because
// memory ran out.
func outside(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	exit := new(exec.ExitError)
	if err == nil || !errors.As(err, &exit) {
		return err
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if ok && (status.Signal() == syscall.SIGKILL || status.Signal() == syscall.SIGTERM) {
		return fmt.Errorf("%w: %w", ErrStopped, err)
	}
	return nil
}

// report is what ffmpeg says of one file.
type report struct {
	damage    string
	stray     int       // packets of an MP3 that are no sound
	length    float64   // as the file names it, in seconds; 0: not known
	guessed   bool      // length is only an estimate
	end       float64   // of the last frame, in seconds
	momentary []float64 // the loudness of the 400 ms before each frame's end
	lufs      float64   // of the whole
	peak      float64   // 1 is full scale
}

// opened takes a line of the log of opening the file.
func (r *report) opened(line string) {
	if guessLine.MatchString(line) {
		r.guessed = true
		return
	}
	if found := lengthLine.FindStringSubmatch(line); found != nil {
		r.length = number(found[1])*3600 + number(found[2])*60 + number(found[3])
	}
}

// complain takes a line of the log of decoding. In doubt an error is
// damage: the owner can still store the folder, a broken file taken for
// whole is lost.
func (r *report) complain(line string) {
	found := errorLine.FindStringSubmatch(line)
	switch {
	case found == nil, besideLine.MatchString(line), found[1] == noHeader:
	case strayLine.MatchString(line):
		r.stray++
	case r.damage == "":
		r.damage = shorten(found[1])
	}
}

// value takes a line of the values.
func (r *report) value(line string) {
	if found := frameLine.FindStringSubmatch(line); found != nil {
		r.end = number(found[1]) + step
		return
	}
	found := valueLine.FindStringSubmatch(line)
	if found == nil {
		return
	}
	value, err := strconv.ParseFloat(found[2], 64)
	if err != nil {
		return
	}
	switch found[1] {
	case "M":
		r.momentary = append(r.momentary, value)
	case "I":
		r.lufs = value
	default:
		r.peak = max(r.peak, value)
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
	case !r.guessed && r.end < r.length-shortBy:
		r.damage = fmt.Sprintf("ends after %.1f of %.1f seconds", r.end, r.length)
	}
}

func number(text string) float64 {
	value, _ := strconv.ParseFloat(text, 64)
	return value
}

// result judges a run that ended with err.
func (r *report) result(err error) (model.Loudness, error) {
	r.judge()
	exit := new(exec.ExitError)
	if err != nil && (!errors.As(err, &exit) || !exit.Exited() || r.damage == "") {
		return model.Loudness{}, fmt.Errorf("ffmpeg: %w", err)
	}
	if r.damage != "" {
		return model.Loudness{Damage: r.damage}, nil
	}

	// A sound shorter than one frame has no values.
	if len(r.momentary) == 0 && r.length == 0 {
		return model.Loudness{}, errOutput
	}
	if len(r.momentary) == 0 || r.lufs <= absoluteGate {
		return model.Loudness{LUFS: absoluteGate, Peak: r.peak}, nil
	}
	return model.Loudness{LUFS: r.lufs, Peak: r.peak, Blocks: r.blocks()}, nil
}

// blocks counts what EBU R 128 takes for the loudness: all that is not
// silence and not far below the mean of the rest.
func (r *report) blocks() int {
	var sum float64
	var loud []float64
	for _, block := range r.momentary {
		if block > absoluteGate {
			loud = append(loud, block)
			sum += math.Pow(10, block/10)
		}
	}
	gate := 10*math.Log10(sum/float64(len(loud))) + relativeGate

	count := 0
	for _, block := range loud {
		if block >= gate {
			count++
		}
	}
	return count
}

func shorten(message string) string {
	letters := []rune(message)
	return string(letters[:min(len(letters), longestMessage)])
}
