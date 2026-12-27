package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"kontor/internal/model"
)

// ErrSlow means a folder does not answer in time.
var ErrSlow = errors.New("the drive does not answer")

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

// BrowserType is the content type of a file browsers play, else "": it has to
// be converted. E.g. ("flac", "01.flac") is "audio/flac", ("alac", "01.m4a")
// is "".
func BrowserType(codec, name string) string {
	if t := browserTypes[codec]; t != "" {
		return t
	}
	return browserTypes[codec+strings.ToLower(filepath.Ext(name))]
}

// ConvertedType is the content type of a converted track.
func ConvertedType() string { return mp3Type }

// OpenTone opens the file at place to listen to it, and returns its real path
// for a program that reads it by name. It gives up with ErrSlow rather than
// wait for a drive that hangs.
func OpenTone(folders Folders, place model.Place) (*os.File, string, fs.FileInfo, error) {
	if stuck.Load() >= mostStuck {
		return nil, "", nil, ErrSlow
	}
	type opened struct {
		file *os.File
		abs  string
		info fs.FileInfo
		err  error
	}
	done := make(chan opened)
	gone := make(chan struct{})

	go func() {
		var out opened
		if out.abs, out.err = folders.Abs(place); out.err == nil {
			out.file, out.err = Open(out.abs)
		}
		if out.err == nil {
			out.info, out.err = out.file.Stat()
		}
		select {
		case done <- out:
		case <-gone:
			stuck.Add(-1)
			if out.file != nil {
				_ = out.file.Close()
			}
		}
	}()

	timer := time.NewTimer(toneWait)
	defer timer.Stop()
	select {
	case out := <-done:
		if out.err != nil && out.file != nil {
			_ = out.file.Close()
			out.file = nil
		}
		return out.file, out.abs, out.info, out.err
	case <-timer.C:
		stuck.Add(1)
		close(gone)
		return nil, "", nil, ErrSlow
	}
}
