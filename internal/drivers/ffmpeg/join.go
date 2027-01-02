package ffmpeg

// Join makes one m4b of the files of an audiobook (G-04), all inside a
// folder next to the target that is removed at the end:
//
//	parts ─► ffprobe each ─┬─ all AAC-LC alike: packets copied ─► joined.aac ─┐
//	                       └─ else: PCM of all ─► one encoder  ─► joined.m4a ─┤
//	                                                                          ▼
//	                        samples per part ─► chapters ─► mux ─► check ─► target

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"kontor/internal/drivers/program"
	"kontor/internal/model"
)

// Part is one file of a book, and the name of its chapter.
type Part struct {
	File string // absolute
	Name string
	// Frayed says that the file is known to lack its last moment: what is
	// there of it is taken.
	Frayed bool
}

// errFailed means ffmpeg failed at more than reading: a full disk, say.
var errFailed = errors.New("ffmpeg failed")

// The bounds of the bit rate a book is encoded with, in bit/s.
const (
	leastBitRate = 64_000
	mostBitRate  = 128_000
)

const (
	mostRate     = 48000 // Hz
	mostChannels = 2
	sampleBytes  = 4 // of f32le
)

// frayedEnd is how much sound a Frayed part may lack. Of an MP3 that is up to 20
// frames: half a second, at 8000 Hz nearly three times that.
const frayedEnd = 1500 * time.Millisecond

// openEnd is how long before its end a Frayed part is no longer read strictly.
const openEnd = 2 * frayedEnd

// method is how the sound gets into the book.
type method int

const (
	methodCopy method = iota
	methodEncode
)

// sound is the sound of all parts in one file, and the samples of each.
type sound struct {
	file    string
	rate    int
	samples []int64
}

// Join writes the parts, in this order, as one m4b to a path where nothing
// lies. Without chapters each part is one. progress, if not nil, is told how
// much of the sound is done. A part whose end is missing is refused only if
// its format tells: Ogg, Opus, MP2, bare AAC and MP3 without a length in the
// file do not. ErrDecode is about the sound of a part: a file that could not be
// reached is none.
func (c *Client) Join(ctx context.Context, parts []Part, chapters []model.Chapter, to string, progress func(time.Duration)) error {
	err := c.join(ctx, parts, chapters, to, progress)
	if errors.Is(err, ErrDecode) && away(err) {
		return fmt.Errorf("%w: %s", errFailed, err)
	}
	return err
}

// unreached are the errors of a file ffmpeg could not get at, as it writes them
// at the end of a line: a share that was away for a moment, say.
var unreached = []syscall.Errno{syscall.ENOENT, syscall.EACCES, syscall.EIO, syscall.ESTALE, syscall.ENOTCONN, syscall.ETIMEDOUT}

func away(err error) bool {
	log := strings.ToLower(err.Error()) + "\n"
	return slices.ContainsFunc(unreached, func(why syscall.Errno) bool { return strings.Contains(log, ": "+why.Error()+"\n") })
}

func (c *Client) join(ctx context.Context, parts []Part, chapters []model.Chapter, to string, progress func(time.Duration)) error {
	if err := refuse(parts, chapters, to); err != nil {
		return err
	}
	sources, err := c.probeAll(ctx, parts)
	if err != nil {
		return err
	}

	work, err := os.MkdirTemp(filepath.Dir(to), ".join-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	if progress == nil {
		progress = func(time.Duration) {}
	}
	joined, err := c.gather(ctx, parts, sources, work, progress)
	if err != nil {
		return err
	}
	book, err := layOut(parts, sources, joined, chapters)
	if err != nil {
		return err
	}

	out := filepath.Join(work, "book.m4b")
	if err := c.mux(ctx, joined.file, book, out); err != nil {
		return err
	}
	if err := c.verify(ctx, out, book); err != nil {
		return err
	}
	// On the disk before it has its name: the originals go once it is there.
	if err := flush(out); err != nil {
		return err
	}
	// A link, unlike a rename, never replaces what appeared meanwhile.
	if err := os.Link(out, to); err != nil {
		return err
	}
	// Not every file system can flush a folder; it says so with EINVAL.
	if err := flush(filepath.Dir(to)); err != nil && !errors.Is(err, syscall.EINVAL) {
		return errors.Join(err, os.Remove(to))
	}
	return nil
}

// flush waits until a file or folder is on the disk.
func flush(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}

// refuse says what is wrong with a request before any work is done.
func refuse(parts []Part, chapters []model.Chapter, to string) error {
	if len(parts) == 0 {
		return errors.New("no files to join")
	}
	for i, chapter := range chapters {
		if chapter.Start < 0 || (i == 0 && chapter.Start != 0) {
			return errors.New("the first chapter must start at 0")
		}
		if i > 0 && chapter.Start.Milliseconds() <= chapters[i-1].Start.Milliseconds() {
			return fmt.Errorf("chapter %d does not start after the one before", i+1)
		}
	}
	_, err := os.Lstat(to)
	if err == nil {
		return fmt.Errorf("%s: %w", to, fs.ErrExist)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// choose copies only AAC-LC of one rate and channel count.
func choose(sources []source) method {
	first := sources[0]
	for _, s := range sources {
		if s.codec != "aac" || s.profile != "LC" || s.rate != first.rate || s.channels != first.channels || s.channels > mostChannels {
			return methodEncode
		}
	}
	return methodCopy
}

func (c *Client) gather(ctx context.Context, parts []Part, sources []source, work string, progress func(time.Duration)) (sound, error) {
	if choose(sources) == methodCopy {
		return c.copyParts(ctx, parts, sources, filepath.Join(work, "joined.aac"), progress)
	}
	return c.encodeParts(ctx, parts, sources, filepath.Join(work, "joined.m4a"), progress)
}

// copyParts puts the AAC packets of all parts behind each other. ADTS is a
// row of packets with nothing around it, so files of it can be appended.
func (c *Client) copyParts(ctx context.Context, parts []Part, sources []source, to string, progress func(time.Duration)) (sound, error) {
	out := sound{file: to, rate: sources[0].rate}
	joined, err := os.Create(to)
	if err != nil {
		return out, err
	}
	defer joined.Close()

	done, disk := int64(0), &sink{to: joined}
	for i, part := range parts {
		err := c.read(ctx, part.File, disk, "-c:a", "copy", "-f", "adts")
		if disk.failed != nil {
			return out, fmt.Errorf("%w: %w", errFailed, disk.failed)
		}
		if err != nil {
			return out, err
		}
		out.samples = append(out.samples, sources[i].packets*frameSamples)
		done += out.samples[i]
		progress(span(done, out.rate))
	}
	return out, joined.Close()
}

// sink keeps why writing failed: ffmpeg only says that its output closed, as
// if the source were at fault.
type sink struct {
	to     io.Writer
	failed error
}

func (s *sink) Write(p []byte) (int, error) {
	n, err := s.to.Write(p)
	if err != nil {
		s.failed = err
	}
	return n, err
}

// strict has ffmpeg end at the first error.
var strict = []string{"-xerror"}

// read sends the first sound of a file to out. Any complaint of ffmpeg
// means the file is damaged: it would go on and leave a gap.
func (c *Client) read(ctx context.Context, file string, out io.Writer, how ...string) error {
	log, err := c.pull(ctx, file, out, strict, how)
	if err == nil && log != "" {
		err = ErrDecode
	}
	if err != nil {
		return fmt.Errorf("%s: %w: %s", file, err, log)
	}
	return nil
}

// readFrayed is read for a file of that length that lacks its last moment,
// where ffmpeg may complain:
//
//	├──────── read first, strictly ────────┤╌╌ openEnd ╌╌┤
//	├──────── then all there is, to out ──────────┤
//
// Strictly with one thread: more read ahead, by the number of processors, and
// would meet the broken end.
func (c *Client) readFrayed(ctx context.Context, file string, length time.Duration, out io.Writer, how ...string) error {
	if sure := length - openEnd; sure > 0 {
		until := append([]string{"-threads", "1", "-t", strconv.FormatFloat(sure.Seconds(), 'f', 3, 64)}, strict...)
		log, err := c.pull(ctx, file, nil, until, []string{"-f", "null"})
		if err == nil && log != "" {
			err = ErrDecode
		}
		if err != nil {
			return fmt.Errorf("%s: %w: %s", file, err, log)
		}
	}

	log, err := c.pull(ctx, file, out, nil, how)
	if err != nil {
		return fmt.Errorf("%s: %w: %s", file, err, log)
	}
	return nil
}

// pull runs ffmpeg over the first sound of a file, with options for reading
// and for writing it, and returns its complaints.
func (c *Client) pull(ctx context.Context, file string, out io.Writer, reading, writing []string) (string, error) {
	args := append([]string{"-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe"}, reading...)
	args = append(append(args, "-i", "file:"+file, "-map", "0:a:0"), writing...)
	cmd := program.Command(ctx, c.program, append(args, "-")...)
	cmd.Stdout = out
	return run(ctx, cmd)
}

// run waits for a command and returns what it wrote to stderr.
func run(ctx context.Context, cmd *exec.Cmd) (string, error) {
	var log bytes.Buffer
	cmd.Stderr = &log

	err := failure(ctx, cmd.Run())
	return strings.TrimSpace(log.String()), err
}

// bitRate is the highest of the sources within the bounds; lossless sources
// get the most.
func bitRate(sources []source) int {
	rate := leastBitRate
	for _, s := range sources {
		if s.lossless() {
			return mostBitRate
		}
		rate = max(rate, s.bitRate)
	}
	return min(rate, mostBitRate)
}

// encodeParts decodes one part after the other into a single encoder: no
// gaps between them, and the samples of each are counted on the way.
func (c *Client) encodeParts(ctx context.Context, parts []Part, sources []source, to string, progress func(time.Duration)) (sound, error) {
	out := sound{file: to}
	channels := 1
	for _, s := range sources {
		out.rate = max(out.rate, min(s.rate, mostRate))
		channels = max(channels, min(s.channels, mostChannels))
	}
	raw := []string{"-f", "f32le", "-ar", strconv.Itoa(out.rate), "-ac", strconv.Itoa(channels)}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	args := append([]string{"-v", "error", "-protocol_whitelist", "file,pipe"}, raw...)
	args = append(args, "-i", "pipe:0", "-c:a", "aac", "-b:a", strconv.Itoa(bitRate(sources)), "-f", "ipod", "file:"+to)
	encoder := program.Command(ctx, c.program, args...)
	var log bytes.Buffer
	encoder.Stderr = &log
	in, err := encoder.StdinPipe()
	if err != nil {
		return out, err
	}
	if err := encoder.Start(); err != nil {
		return out, fmt.Errorf("%w: %w", ErrMissing, err)
	}

	count := &counter{to: in, frame: int64(channels) * sampleBytes, rate: out.rate, progress: progress}
	for i, part := range parts {
		before := count.bytes
		if part.Frayed {
			err = c.readFrayed(ctx, part.File, sources[i].length, count, raw...)
		} else {
			err = c.read(ctx, part.File, count, raw...)
		}
		if err != nil {
			break
		}
		out.samples = append(out.samples, (count.bytes-before)/count.frame)
	}

	// An encoder that gave up is why writing to it failed.
	if count.failed == nil && err != nil {
		stop()
		_ = encoder.Wait()
		return out, err
	}
	_ = in.Close()
	if err := failure(ctx, encoder.Wait()); err != nil {
		return out, writing(err, log.String())
	}
	return out, count.failed
}

// writing says that a run failed which was not only reading.
func writing(err error, log string) error {
	if errors.Is(err, ErrDecode) {
		err = errFailed
	}
	return fmt.Errorf("%w: %s", err, strings.TrimSpace(log))
}

// counter passes PCM on to the encoder and tells the progress each second of
// sound.
type counter struct {
	to       io.Writer
	frame    int64 // bytes of one sample of all channels
	rate     int
	bytes    int64
	told     time.Duration
	failed   error
	progress func(time.Duration)
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.to.Write(p)
	c.bytes += int64(n)
	if err != nil {
		c.failed = err
		return n, err
	}
	if done := span(c.bytes/c.frame, c.rate); done-c.told >= time.Second {
		c.told = done
		c.progress(done)
	}
	return n, nil
}

// span is how long samples of a rate last.
func span(samples int64, rate int) time.Duration {
	whole, rest := samples/int64(rate), samples%int64(rate)
	return time.Duration(whole)*time.Second + time.Duration(rest)*time.Second/time.Duration(rate)
}

// book is what the m4b must hold.
type book struct {
	chapters []model.Chapter
	length   time.Duration // of the sound of all parts
	slack    time.Duration // how far the m4b may differ from it, however many
}

// layOut checks that every part gave as much sound as it says it has, and
// places the chapters.
func layOut(parts []Part, sources []source, joined sound, chapters []model.Chapter) (book, error) {
	out := book{chapters: slices.Clone(chapters)}
	before := int64(0)
	for i, s := range sources {
		got := span(joined.samples[i], joined.rate)
		lacks := s.slack()
		if parts[i].Frayed {
			lacks = max(lacks, frayedEnd)
		}
		if got < s.length-lacks || got > s.length+s.slack() {
			return out, fmt.Errorf("%s: %w: %s of sound, but %s long", parts[i].File, ErrDecode, got, s.length)
		}
		if len(chapters) == 0 {
			out.chapters = append(out.chapters, model.Chapter{Start: span(before, joined.rate), Title: parts[i].Name})
		}
		before += joined.samples[i]
	}

	end := span(before, joined.rate)
	out.length, out.slack = end, span(slackSamples, joined.rate)
	if last := out.chapters[len(out.chapters)-1]; last.Start >= end {
		return out, fmt.Errorf("chapter at %s: the book ends at %s", last.Start, end)
	}
	return out, nil
}

// escape keeps a title one value of an FFMETADATA file.
var escape = strings.NewReplacer(`\`, `\\`, "=", `\=`, ";", `\;`, "#", `\#`,
	"\r\n", "\\\n", "\r", "\\\n", "\n", "\\\n", "\x00", "")

// value is a title in an FFMETADATA file. ffmpeg 9.1 takes the line break
// after a title ending in a backslash as part of it, so such a one gets a
// space: `AC\` becomes `AC\ `.
func value(title string) string {
	if strings.HasSuffix(title, `\`) {
		title += " "
	}
	return escape.Replace(title)
}

// metadata is the chapters as ffmpeg reads them, in milliseconds. Each ends
// where the next starts.
func metadata(b book) string {
	var out strings.Builder
	out.WriteString(";FFMETADATA1\n")
	for i, chapter := range b.chapters {
		end := b.length
		if i+1 < len(b.chapters) {
			end = b.chapters[i+1].Start
		}
		fmt.Fprintf(&out, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n",
			chapter.Start.Milliseconds(), max(end, chapter.Start).Milliseconds(), value(chapter.Title))
	}
	return out.String()
}

// mux puts sound and chapters into the m4b, no tags: TagLib writes those.
func (c *Client) mux(ctx context.Context, joined string, b book, to string) error {
	list := to + ".chapters"
	if err := os.WriteFile(list, []byte(metadata(b)), 0o600); err != nil {
		return err
	}
	cmd := program.Command(ctx, c.program, "-nostdin", "-v", "error", "-protocol_whitelist", "file",
		"-i", "file:"+joined, "-f", "ffmetadata", "-i", "file:"+list,
		"-map", "0:a:0", "-map_metadata", "1", "-map_chapters", "1", "-c", "copy", "-f", "ipod", "file:"+to)

	log, err := run(ctx, cmd)
	if err != nil {
		return writing(err, log)
	}
	return nil
}
