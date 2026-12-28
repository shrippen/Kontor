package inbox

import (
	"errors"
	"io/fs"
	"path"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Listening to a folder of the inbox before it is stored (L-10). Only reading.
//
//	folder Kontor knows + file in it ─► files.Listen

// UsePlayer lets formats that browsers cannot play be converted.
func (s *Service) UsePlayer(p files.Converting) { s.player = p }

// Heard is a track of a folder of the inbox.
type Heard struct {
	Name string // below the folder
	model.Track
}

// Heard reads the tracks of a folder, in the order they are heard. It reads
// the disk: a page asks for it apart from itself. A file that cannot be read
// is left out.
func (s *Service) Heard(folder string) ([]Heard, error) {
	_, err := s.known(folder)
	if errors.Is(err, ErrNoFolder) {
		return nil, files.ErrNoTrack
	}
	if err != nil {
		return nil, err
	}
	names, err := scan.HeardNames(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, files.ErrOutside) {
		return nil, files.ErrNoTrack
	}
	if err != nil {
		return nil, err
	}

	var out []Heard
	for _, name := range names {
		track, err := scan.Heard(s.folders, model.Place{Root: model.RootInbox, Rel: path.Join(folder, name)})
		if errors.Is(err, files.ErrSlow) {
			return nil, err
		}
		if err == nil {
			out = append(out, Heard{Name: name, Track: track})
		}
	}
	return out, nil
}

// Listen returns a file of a folder of the inbox to listen to. Only music
// below a folder Kontor knows is opened. The caller closes Tone.File.
func (s *Service) Listen(folder, name string, how files.Listening) (files.Tone, error) {
	if _, err := s.known(folder); err != nil {
		return files.Tone{}, files.ErrNoTrack
	}
	// Not what the list leaves out: hidden files, and what leads elsewhere.
	heard, err := scan.Audible(s.folders, model.Place{Root: model.RootInbox, Rel: folder}, name)
	if err != nil {
		return files.Tone{}, err
	}
	if !heard {
		return files.Tone{}, files.ErrNoTrack
	}
	place := model.Place{Root: model.RootInbox, Rel: path.Join(folder, name)}
	track, err := scan.Heard(s.folders, place)
	if errors.Is(err, files.ErrSlow) {
		return files.Tone{}, err
	}
	if err != nil {
		return files.Tone{}, files.ErrNoTrack
	}
	return files.Listen(s.folders, place, files.Hearable{Codec: track.Audio.Codec, Length: track.Length}, how, s.player)
}
