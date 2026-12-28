package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"kontor/internal/model"
)

var (
	// ErrSlow means a folder does not answer in time.
	ErrSlow = errors.New("the drive does not answer")
	// ErrNoTrack means there is no such track, or its file is gone.
	ErrNoTrack = model.NotFound("there is no such track")
	// ErrNoPlayer means there is no ffmpeg to convert with.
	ErrNoPlayer = model.Unavailable("ffmpeg is missing: this format cannot be played")
)

// Converting turns files into MP3 while they are listened to.
type Converting interface {
	Play(ctx context.Context, file string, from time.Duration, out io.Writer) error
	Free() error
	Stop()
}

// toneWait is how long opening a track to listen to may take; a variable for
// the test.
var toneWait = 5 * time.Second

const (
	// mostStuck is how many opens may be waited for by nobody any more; with
	// more, none is begun: each holds a thread until the drive answers.
	mostStuck = 4
	// mp3Type is what a converted track is.
	mp3Type = "audio/mpeg"
)

// stuck counts the opens that were given up on and have not ended.
var stuck atomic.Int32

// Listening says how a track is to be heard.
type Listening int

const (
	AsItIs    Listening = iota // the file, if browsers play its format
	Converted                  // as MP3, e.g. when a browser could not play the file
)

// Tone is a track to listen to: its file, or what converts it.
type Tone struct {
	Type   string // e.g. "audio/flac"
	Length time.Duration
	Name   string // of the file
	// File is the track as it is, to be closed; nil when it is converted.
	File    *os.File
	Changed time.Time
	// Convert writes the sound from "from" on as MP3; Free says whether it can
	// now. Both are nil when File is set.
	Convert func(ctx context.Context, from time.Duration, out io.Writer) error
	Free    func() error
}

// browserTypes are the formats every current browser plays, by the codec as
// TagLib names it and, where the codec has several containers, the extension.
var browserTypes = map[string]string{
	"mpeg":      mp3Type,
	"flac.flac": "audio/flac",
	"aac.m4a":   "audio/mp4",
	"aac.m4b":   "audio/mp4",
	"aac.mp4":   "audio/mp4",
	"aac.aac":   "audio/aac",
	"vorbis":    "audio/ogg",
	"opus":      "audio/ogg",
	"pcm.wav":   "audio/wav",
}

// neverFLAC are extensions of formats that cannot hold FLAC: such a file is
// a misnamed FLAC file (#288), e.g. "01.mp3".
var neverFLAC = []string{".mp3", ".wav", ".aac", ".aif", ".aiff", ".wma"}

// BrowserType is the content type of a file browsers play, else "": it has to
// be converted. E.g. ("flac", "01.flac") is "audio/flac", ("alac", "01.m4a")
// is "".
func BrowserType(codec, name string) string {
	if t := browserTypes[codec]; t != "" {
		return t
	}
	ext := strings.ToLower(filepath.Ext(name))
	if codec == "flac" && slices.Contains(neverFLAC, ext) {
		ext = ".flac"
	}
	return browserTypes[codec+ext]
}

// ConvertedType is the content type of a converted track.
func ConvertedType() string { return mp3Type }

// Hearable is what is known of a track before it is played.
type Hearable struct {
	Codec  string // as TagLib names it
	Length time.Duration
}

// Listen returns the track at place to listen to, converted by player if
// asked or if browsers do not play it. Who calls it has checked that the place
// is one the owner may hear. The caller closes Tone.File.
func Listen(folders Folders, place model.Place, what Hearable, how Listening, player Converting) (Tone, error) {
	file, abs, info, err := OpenTone(folders, place)
	if errors.Is(err, ErrSlow) {
		return Tone{}, err
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOdd) || errors.Is(err, ErrOutside) {
		return Tone{}, ErrNoTrack
	}
	if err != nil {
		return Tone{}, fmt.Errorf("listen: %w", err)
	}

	name := filepath.Base(abs)
	tone := Tone{Name: name, Length: what.Length, Changed: info.ModTime(), File: file, Type: BrowserType(what.Codec, name)}
	if how == AsItIs && tone.Type != "" {
		return tone, nil
	}
	// ffmpeg opens it by its name; that the file is there was just seen.
	_ = file.Close()
	if player == nil {
		return Tone{}, ErrNoPlayer
	}
	tone.File, tone.Type, tone.Free = nil, ConvertedType(), player.Free
	tone.Convert = func(ctx context.Context, from time.Duration, out io.Writer) error {
		return player.Play(ctx, abs, from, out)
	}
	return tone, nil
}

// OpenTone opens the file at place to listen to it, and returns its real path
// for a program that reads it by name. It gives up with ErrSlow rather than
// wait for a drive that hangs.
func OpenTone(folders Folders, place model.Place) (*os.File, string, fs.FileInfo, error) {
	type opened struct {
		file *os.File
		abs  string
		info fs.FileInfo
	}
	out, err := Timely(func() (opened, error) {
		var out opened
		var err error
		if out.abs, err = folders.Abs(place); err == nil {
			out.file, err = Open(out.abs)
		}
		if err == nil {
			out.info, err = out.file.Stat()
		}
		if err != nil && out.file != nil {
			_ = out.file.Close()
			out.file = nil
		}
		return out, err
	}, func(late opened) {
		if late.file != nil {
			_ = late.file.Close()
		}
	})
	return out.file, out.abs, out.info, err
}

// Timely returns what read gives, or ErrSlow rather than wait for a drive that
// hangs. What comes after that goes to drop, which may be nil.
func Timely[T any](read func() (T, error), drop func(T)) (T, error) {
	var none T
	if stuck.Load() >= mostStuck {
		return none, ErrSlow
	}
	type result struct {
		value T
		err   error
	}
	done := make(chan result)
	gone := make(chan struct{})

	go func() {
		var out result
		out.value, out.err = read()
		select {
		case done <- out:
		case <-gone:
			stuck.Add(-1)
			if drop != nil {
				drop(out.value)
			}
		}
	}()

	timer := time.NewTimer(toneWait)
	defer timer.Stop()
	select {
	case out := <-done:
		return out.value, out.err
	case <-timer.C:
		stuck.Add(1)
		close(gone)
		return none, ErrSlow
	}
}
