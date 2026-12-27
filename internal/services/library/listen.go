package library

import (
	"errors"
	"path"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/model"
)

// Listening to a track (L-10). Only reading: also while read-only.
//
//	folder + name ─► track in the catalogue ─► open the file ─┬─► as it is
//	                                                          └─► ffmpeg ─► MP3

// Tone, Listening and Converting are what pages and wiring need of files.
type (
	Tone       = files.Tone
	Listening  = files.Listening
	Converting = files.Converting
)

const (
	AsItIs    = files.AsItIs
	Converted = files.Converted
)

var (
	// ErrNoTrack means the catalogue has no such track, or its file is gone.
	ErrNoTrack = files.ErrNoTrack
	// ErrNoPlayer means there is no ffmpeg to convert with.
	ErrNoPlayer = files.ErrNoPlayer
	// ErrNoSlot means as many tracks are converted as may be.
	ErrNoSlot = ffmpeg.ErrBusy
	// ErrSlow means the drive of the music does not answer.
	ErrSlow = files.ErrSlow
)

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
	place := model.Place{Root: model.RootLibrary, Rel: path.Join(folder, track.Name)}
	return files.Listen(s.folders, place, files.Hearable{Codec: track.Audio.Codec, Length: track.Length}, how, s.player)
}
