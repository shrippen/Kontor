package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/model"
)

// Listening to a track (L-10). Only reading: also while read-only.
//
//	folder + name ─► track in the catalogue ─► open the file ─┬─► as it is
//	                                                          └─► ffmpeg ─► MP3

// Tone and Listening are what pages need to know of files.Tone.
type (
	Tone      = files.Tone
	Listening = files.Listening
)

const (
	AsItIs    = files.AsItIs
	Converted = files.Converted
)

var (
	// ErrNoTrack means the catalogue has no such track, or its file is gone.
	ErrNoTrack = model.NotFound("there is no such track")
	// ErrNoPlayer means there is no ffmpeg to convert with.
	ErrNoPlayer = model.Unavailable("ffmpeg is missing: this format cannot be played")
	// ErrNoSlot means as many tracks are converted as may be.
	ErrNoSlot = ffmpeg.ErrBusy
	// ErrSlow means the drive of the music does not answer.
	ErrSlow = files.ErrSlow
)

// Converting turns files into MP3 while they are listened to.
type Converting interface {
	Play(ctx context.Context, file string, from time.Duration, out io.Writer) error
	Free() error
	Stop()
}

// UsePlayer lets formats that browsers cannot play be converted.
func (s *Service) UsePlayer(p Converting) { s.player = p }

// Hush ends all converting, as the program ends.
func (s *Service) Hush() {
	if s.player != nil {
		s.player.Stop()
	}
}

// PlaysAsItIs says whether browsers play this track without converting.
func PlaysAsItIs(t model.TrackRow) bool { return files.BrowserType(t.Audio.Codec, t.Name) != "" }

// Listen returns a track of the catalogue to listen to. Only files the
// catalogue names are opened; a track that cannot be read is none. The caller
// closes Tone.File.
func (s *Service) Listen(folder, name string, how Listening) (Tone, error) {
	track, err := s.albums.Track(folder, name)
	if errors.Is(err, ErrNoAlbum) || err == nil && track.Problem != "" {
		return Tone{}, ErrNoTrack
	}
	if err != nil {
		return Tone{}, err
	}

	file, abs, info, err := files.OpenTone(s.folders, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, track.Name)})
	if errors.Is(err, ErrSlow) {
		return Tone{}, err
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, files.ErrOdd) || errors.Is(err, files.ErrOutside) {
		return Tone{}, ErrNoTrack
	}
	if err != nil {
		return Tone{}, fmt.Errorf("listen: %w", err)
	}

	tone := Tone{Name: track.Name, Length: track.Length, Changed: info.ModTime(), File: file,
		Type: files.BrowserType(track.Audio.Codec, track.Name)}
	if how == AsItIs && tone.Type != "" {
		return tone, nil
	}
	// ffmpeg opens it by its name; that the file is there was just seen.
	_ = file.Close()
	if s.player == nil {
		return Tone{}, ErrNoPlayer
	}
	player := s.player
	tone.File, tone.Type, tone.Free = nil, files.ConvertedType(), player.Free
	tone.Convert = func(ctx context.Context, from time.Duration, out io.Writer) error {
		return player.Play(ctx, abs, from, out)
	}
	return tone, nil
}
