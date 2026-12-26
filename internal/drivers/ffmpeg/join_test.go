package ffmpeg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

func realClient(t *testing.T) *Client {
	t.Helper()
	client, err := New(Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	return client
}

// makeTone writes a tone of so many seconds; how are the options of the output.
func makeTone(t *testing.T, c *Client, file string, seconds float64, how ...string) Part {
	t.Helper()
	args := []string{"-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=44100:duration=%g", seconds)}
	made, err := exec.Command(c.program, append(append(args, how...), "file:"+file)...).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(made))
	}
	return Part{File: file, Name: filepath.Base(file)}
}

// join joins into a fresh folder, which must hold the book and nothing else.
func join(t *testing.T, c *Client, parts []Part, chapters []model.Chapter) (report, []source) {
	t.Helper()
	dir := t.TempDir()
	to := filepath.Join(dir, "book.m4b")
	if err := c.Join(context.Background(), parts, chapters, to, nil); err != nil {
		t.Fatal(err)
	}
	only(t, dir, "book.m4b")

	found, err := c.probe(context.Background(), to, "-show_chapters", "-count_packets")
	if err != nil {
		t.Fatal(err)
	}
	sources, err := c.probeAll(context.Background(), parts)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Streams) == 0 || found.Streams[0].Codec != "aac" {
		t.Fatalf("streams: %+v", found.Streams)
	}
	for _, stream := range found.Streams {
		if stream.Kind == "video" {
			t.Error("a picture came along")
		}
	}
	return found, sources
}

func only(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("in %s: %q, want %q", dir, got, names)
	}
}

func starts(t *testing.T, found report, want ...time.Duration) {
	t.Helper()
	if len(found.Chapters) != len(want) {
		t.Fatalf("%d chapters, want %d", len(found.Chapters), len(want))
	}
	for i, chapter := range found.Chapters {
		if (duration(chapter.Start) - want[i]).Abs() > chapterSlack {
			t.Errorf("chapter %d at %s, want %s", i+1, chapter.Start, want[i])
		}
	}
}

// titles joins and returns the titles of the chapters.
func titles(t *testing.T, c *Client, parts []Part, chapters []model.Chapter) []string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "book.m4b")
	if err := c.Join(context.Background(), parts, chapters, to, nil); err != nil {
		t.Fatal(err)
	}
	text, err := exec.Command(filepath.Join(filepath.Dir(c.program), probeProgram),
		"-v", "error", "-show_chapters", "-of", "json", to).Output()
	if err != nil {
		t.Fatal(err)
	}
	var found struct {
		Chapters []struct {
			Tags struct {
				Title string `json:"title"`
			} `json:"tags"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(text, &found); err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, chapter := range found.Chapters {
		out = append(out, chapter.Tags.Title)
	}
	return out
}

// AAC alike is copied: as many packets come out as went in, at the bit rate
// they had. Names with any character must do.
func TestJoinCopies(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	parts := []Part{}
	for _, name := range []string{"it's.m4a", "two\nlines.m4a", "-dash.m4a", "Über: $(x).m4a"} {
		parts = append(parts, makeTone(t, c, filepath.Join(dir, name), 1.5, "-c:a", "aac", "-b:a", "40k"))
	}
	parts = append(parts, makeTone(t, c, filepath.Join(dir, "bare.aac"), 1.5, "-c:a", "aac", "-b:a", "40k"))

	found, sources := join(t, c, parts, nil)
	packets, want, before := int64(0), []time.Duration{}, int64(0)
	for _, s := range sources {
		want = append(want, span(before, s.rate))
		before += s.packets * frameSamples
		packets += s.packets
	}
	if got := found.Streams[0].Packets; got != strconv.FormatInt(packets, 10) {
		t.Errorf("%s packets, the sources %d: encoded anew", got, packets)
	}
	if rate, _ := strconv.Atoi(found.Streams[0].BitRate); rate > 56_000 {
		t.Errorf("bit rate %d", rate)
	}
	starts(t, found, want...)
}

func TestJoinEncodes(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	mp3 := makeTone(t, c, filepath.Join(dir, "a.mp3"), 2, "-c:a", "libmp3lame", "-b:a", "96k")
	m4a := makeTone(t, c, filepath.Join(dir, "b.m4a"), 3, "-c:a", "aac", "-b:a", "48k", "-ac", "2", "-ar", "22050")
	flac := makeTone(t, c, filepath.Join(dir, "c.flac"), 2)

	for name, want := range map[string]struct {
		parts    []Part
		channels int
		bitRate  int
	}{
		"mixed": {[]Part{mp3, m4a}, 2, 96_000},
		"flac":  {[]Part{flac, flac}, 1, 128_000},
	} {
		sources, err := c.probeAll(context.Background(), want.parts)
		if err != nil {
			t.Fatal(err)
		}
		if got := bitRate(sources); choose(sources) != methodEncode || got != want.bitRate {
			t.Errorf("%s: %d bit/s", name, got)
		}

		found, _ := join(t, c, want.parts, nil)
		stream := found.Streams[0]
		if stream.Channels != want.channels || stream.Rate != "44100" {
			t.Errorf("%s: %+v", name, stream)
		}
		starts(t, found, 0, 2*time.Second)
	}
}

func TestBitRate(t *testing.T) {
	for want, rate := range map[int]int{64_000: 32_000, 96_000: 96_000, 128_000: 320_000} {
		if got := bitRate([]source{{codec: "mp3", bitRate: rate}}); got != want {
			t.Errorf("%d: %d", rate, got)
		}
	}
}

func TestJoinNames(t *testing.T) {
	c := realClient(t)
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.m4a"), 1, "-c:a", "aac")
	names := []string{"a=b; #c \\ d", "two\nlines", "end \\", "[CHAPTER]", "Über ' \" 世界"}
	parts := []Part{}
	for _, name := range names {
		parts = append(parts, Part{File: part.File, Name: name})
	}

	want := strings.Replace(strings.Join(names, "|"), `end \`, `end \ `, 1)
	if got := titles(t, c, parts, nil); strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}

// One file may get chapters of its own, more than 255 of them too.
func TestJoinOwnChapters(t *testing.T) {
	c := realClient(t)
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.mp3"), 30)
	chapters := []model.Chapter{}
	for i := range 300 {
		chapters = append(chapters, model.Chapter{Start: time.Duration(i) * 99 * time.Millisecond, Title: strconv.Itoa(i)})
	}

	for _, count := range []int{2, len(chapters)} {
		got := titles(t, c, []Part{part}, chapters[:count])
		if len(got) != count || got[count-1] != strconv.Itoa(count-1) {
			t.Errorf("%d: %d titles %.80q", count, len(got), got)
		}
	}
}

func TestJoinOneFile(t *testing.T) {
	c := realClient(t)
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.m4a"), 2, "-c:a", "aac")
	found, _ := join(t, c, []Part{part}, nil)
	starts(t, found, 0)
}

// Errors of single parts must not add up.
func TestJoinMany(t *testing.T) {
	c := realClient(t)
	const count, length = 200, 200 * time.Millisecond
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.flac"), length.Seconds())
	parts, want := []Part{}, []time.Duration{}
	for i := range count {
		parts = append(parts, Part{File: part.File, Name: strconv.Itoa(i)})
		want = append(want, time.Duration(i)*length)
	}

	// Not join, which would read all 200 again.
	to := filepath.Join(t.TempDir(), "book.m4b")
	if err := c.Join(context.Background(), parts, nil, to, nil); err != nil {
		t.Fatal(err)
	}
	found, err := c.probe(context.Background(), to, "-show_chapters")
	if err != nil {
		t.Fatal(err)
	}
	starts(t, found, want...)
}

func TestJoinPictures(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	cover := filepath.Join(dir, "cover.jpg")
	if made, err := exec.Command(c.program, "-v", "error", "-f", "lavfi", "-i", "color=size=32x32", "-frames:v", "1", cover).CombinedOutput(); err != nil {
		t.Fatal(err, string(made))
	}
	picture := []string{"-i", cover, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic", "-metadata", "title=Old"}

	probe := filepath.Join(filepath.Dir(c.program), probeProgram)
	for _, name := range []string{"a.m4a", "a.mp3"} {
		part := makeTone(t, c, filepath.Join(dir, name), 1, picture...)
		join(t, c, []Part{part, part}, nil) // checks for video

		to := filepath.Join(t.TempDir(), "book.m4b")
		if err := c.Join(context.Background(), []Part{part}, nil, to, nil); err != nil {
			t.Fatal(err)
		}
		tags, err := exec.Command(probe, "-v", "error", "-show_entries", "format_tags=title", to).Output()
		if err != nil || strings.Contains(string(tags), "Old") {
			t.Errorf("%s: %q %v", name, tags, err)
		}
	}
}

func TestJoinRefuses(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	parts := []Part{makeTone(t, c, filepath.Join(dir, "a.m4a"), 2, "-c:a", "aac")}
	to := filepath.Join(dir, "book.m4b")
	at := func(starts ...time.Duration) []model.Chapter {
		out := []model.Chapter{}
		for _, start := range starts {
			out = append(out, model.Chapter{Start: start})
		}
		return out
	}

	for name, chapters := range map[string][]model.Chapter{
		"not at 0":       at(time.Second),
		"negative":       at(-time.Second),
		"not ascending":  at(0, time.Second, time.Second),
		"behind the end": at(0, time.Minute),
	} {
		if err := c.Join(context.Background(), parts, chapters, to, nil); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if err := c.Join(context.Background(), nil, nil, to, nil); err == nil {
		t.Error("no files: taken")
	}
	only(t, dir, "a.m4a")

	if err := os.WriteFile(to, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Join(context.Background(), parts, nil, to, nil); !errors.Is(err, fs.ErrExist) {
		t.Errorf("target there: %v", err)
	}
	if got, err := os.ReadFile(to); err != nil || string(got) != "mine" {
		t.Errorf("%q %v", got, err)
	}
}

// damage cuts a file in half, or overwrites its middle.
func damage(t *testing.T, file, how string) {
	t.Helper()
	sound, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if how == "cut" {
		sound = sound[:len(sound)/2]
	}
	if how == "junk" {
		for i := len(sound) / 3; i < len(sound)/3*2; i++ {
			sound[i] = byte(i*131 + i/7)
		}
	}
	if err := os.WriteFile(file, sound, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestJoinDamaged(t *testing.T) {
	c := realClient(t)
	for _, test := range []struct {
		name, how string
		options   []string
	}{
		{"a.m4a", "cut", []string{"-c:a", "aac"}},
		{"fast.m4a", "cut", []string{"-c:a", "aac", "-movflags", "+faststart"}},
		{"a.m4a", "junk", []string{"-c:a", "aac", "-movflags", "+faststart"}},
		{"a.aac", "junk", []string{"-c:a", "aac"}},
		{"a.mp3", "cut", nil},
		{"a.mp3", "junk", nil},
		{"a.flac", "cut", nil},
		{"a.flac", "junk", nil},
	} {
		dir, out := t.TempDir(), t.TempDir()
		whole := makeTone(t, c, filepath.Join(dir, "whole-"+test.name), 5, test.options...)
		broken := makeTone(t, c, filepath.Join(dir, test.name), 5, test.options...)
		damage(t, broken.File, test.how)

		err := c.Join(context.Background(), []Part{whole, broken}, nil, filepath.Join(out, "book.m4b"), nil)
		if err == nil || !strings.Contains(err.Error(), broken.File) && !strings.Contains(err.Error(), "book.m4b") {
			t.Errorf("%s %s %v: %v", test.name, test.how, test.options, err)
		}
		only(t, out)
	}
}

func TestJoinCancel(t *testing.T) {
	c := realClient(t)
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.flac"), 120)
	out := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	told := []time.Duration{}
	err := c.Join(ctx, []Part{part, part}, nil, filepath.Join(out, "book.m4b"), func(done time.Duration) {
		told = append(told, done)
		cancel()
	})
	if !errors.Is(err, context.Canceled) || len(told) == 0 {
		t.Errorf("%v, told %v", err, told)
	}
	only(t, out)
}

func TestJoinProgress(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	for name, options := range map[string][]string{"a.m4a": {"-c:a", "aac"}, "a.flac": nil} {
		part := makeTone(t, c, filepath.Join(dir, name), 3, options...)
		last := time.Duration(0)
		err := c.Join(context.Background(), []Part{part, part}, nil, filepath.Join(dir, name+".m4b"), func(done time.Duration) {
			if done < last {
				t.Errorf("%s: %s after %s", name, done, last)
			}
			last = done
		})
		if err != nil || last < 5*time.Second || last > 7*time.Second {
			t.Errorf("%s: %s %v", name, last, err)
		}
	}
}

// ffmpeg may fail while writing, as on a full disk: nothing stays.
func TestJoinWriteFails(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	aac := makeTone(t, c, filepath.Join(dir, "a.m4a"), 3, "-c:a", "aac")
	flac := makeTone(t, c, filepath.Join(dir, "a.flac"), 30)
	probe, err := exec.LookPath(probeProgram)
	if err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		part Part
		at   string
	}{
		"mux":     {aac, "ffmetadata"},
		"encoder": {flac, "pipe:0"},
	} {
		broken := fake(t, `case "$*" in *`+test.at+`*) echo "No space left on device" >&2; exit 1;; esac; exec `+c.program+` "$@"`)
		if err := os.Symlink(probe, filepath.Join(filepath.Dir(broken.program), probeProgram)); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		err := broken.Join(context.Background(), []Part{test.part}, nil, filepath.Join(out, "book.m4b"), nil)
		if !errors.Is(err, errFailed) || !strings.Contains(err.Error(), "No space") {
			t.Errorf("%s: %v", name, err)
		}
		only(t, out)
	}
}

// ffprobe tells the rate that comes out, twice that of the packets, for
// HE-AAC: a bare .aac was taken for half as long and refused.
func TestSoundLengthBare(t *testing.T) {
	for profile, want := range map[string]time.Duration{"LC": 1024 * time.Millisecond, "HE-AAC": 2048 * time.Millisecond, "HE-AACv2": 2048 * time.Millisecond} {
		var found report
		text := `{"streams":[{"codec_type":"audio","codec_name":"aac","profile":"` + profile + `","sample_rate":"48000","channels":2,"nb_read_packets":"48","duration":"9"}],"format":{"format_name":"aac"}}`
		if err := json.Unmarshal([]byte(text), &found); err != nil {
			t.Fatal(err)
		}
		if got, ok := firstSound(found); !ok || got.length != want {
			t.Errorf("%s: %s, want %s", profile, got.length, want)
		}
	}
}

// The m4b may differ from its sound by one part's slack, however many parts
// it has: with 200 of them 18 s could go missing.
func TestJoinSlack(t *testing.T) {
	var parts []Part
	var sources []source
	joined := sound{rate: 44100}
	for range 200 {
		parts = append(parts, Part{File: "x", Name: "x"})
		sources = append(sources, source{rate: 44100, length: time.Minute})
		joined.samples = append(joined.samples, 60*44100)
	}
	book, err := layOut(parts, sources, joined, nil)
	if err != nil {
		t.Fatal(err)
	}
	if book.length != 200*time.Minute || book.slack > 100*time.Millisecond {
		t.Errorf("%s give or take %s", book.length, book.slack)
	}
}

// A full disk is not the fault of the source, whose sound is copied.
func TestJoinCopyFullDisk(t *testing.T) {
	const full = "/dev/full"
	if _, err := os.Stat(full); err != nil {
		t.Skip(err)
	}
	c := realClient(t)
	part := makeTone(t, c, filepath.Join(t.TempDir(), "n.m4a"), 2, "-c:a", "aac")
	sources, err := c.probeAll(context.Background(), []Part{part})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.copyParts(context.Background(), []Part{part}, sources, full, func(time.Duration) {})
	if !errors.Is(err, errFailed) || errors.Is(err, errDecode) {
		t.Errorf("%v", err)
	}
}

// A book whose folder cannot be flushed is an error, so it does not stay
// under its name: the next try would find the place taken.
func TestJoinFlushFails(t *testing.T) {
	c := realClient(t)
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	part := makeTone(t, c, filepath.Join(t.TempDir(), "a.m4a"), 1, "-c:a", "aac")
	out := t.TempDir()
	if err := os.Chmod(out, 0o300); err != nil {
		t.Fatal(err)
	}
	err := c.Join(context.Background(), []Part{part}, nil, filepath.Join(out, "book.m4b"), nil)
	if chmod := os.Chmod(out, 0o700); chmod != nil {
		t.Fatal(chmod)
	}
	if err == nil {
		t.Error("no error")
	}
	// The working folder stays here: such a folder cannot be emptied either.
	if _, err := os.Lstat(filepath.Join(out, "book.m4b")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the book is there: %v", err)
	}
}

// What a book was joined with is read again; an mp3 without chapters has none.
func TestChapters(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	part := makeTone(t, c, filepath.Join(dir, "a.mp3"), 3)
	want := []model.Chapter{{Title: "Fög"}, {Start: 1500 * time.Millisecond, Title: "Sea"}}
	book := filepath.Join(dir, "b.m4b")
	if err := c.Join(context.Background(), []Part{part}, want, book, nil); err != nil {
		t.Fatal(err)
	}

	if got, err := c.Chapters(context.Background(), book); err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := c.Chapters(context.Background(), part.File); err != nil || len(got) != 0 {
		t.Errorf("mp3: %+v, %v", got, err)
	}
	if _, err := c.Chapters(context.Background(), filepath.Join(dir, "none.m4b")); err == nil {
		t.Error("read a file that is not there")
	}
}

// Decode tells the length of the sound that is there, or 0 for a file with a
// damage it complains of.
func TestDecode(t *testing.T) {
	c := realClient(t)
	const seconds = 10
	whole := func(name string, how ...string) (string, []byte) {
		file := makeTone(t, c, filepath.Join(t.TempDir(), name), seconds, how...).File
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return file, content
	}
	decode := func(file string) time.Duration {
		length, err := c.Decode(context.Background(), file)
		if err != nil {
			t.Fatal(err)
		}
		return length
	}

	for _, name := range []string{"a.mp3", "a.m4a", "a.flac"} {
		file, content := whole(name)
		if got := decode(file); (got - seconds*time.Second).Abs() > 100*time.Millisecond {
			t.Errorf("%s: %s", name, got)
		}

		if err := os.WriteFile(file, content[:len(content)*6/10], 0o600); err != nil {
			t.Fatal(err)
		}
		if got := decode(file); got > 8*time.Second {
			t.Errorf("%s cut off: %s", name, got)
		}

		if name == "a.flac" {
			continue // ffmpeg passes over it, see Decode
		}
		clear(content[len(content)/2 : len(content)/2+len(content)/10])
		if err := os.WriteFile(file, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := decode(file); got != 0 {
			t.Errorf("%s damaged: %s", name, got)
		}
	}

	ctx, stop := context.WithCancel(context.Background())
	stop()
	file, _ := whole("b.mp3")
	if _, err := c.Decode(ctx, file); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}
