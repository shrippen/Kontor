package inbox

import (
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// bootlegs is what the files of the folders in bootleg say. They are never
// searched, so no search keeps it, and a page reads no file. In memory
// only: a pass reads it again after a start.
type bootlegs struct {
	mu sync.Mutex
	by map[string]bootleg
}

type bootleg struct {
	unit  model.Found     // what the folder held when it was read
	names model.Candidate // the artist and title it is stored under (E-03)
	sound model.Sound
	err   error // what the read said, said again while it is kept
}

// readBootleg reads a folder of bootleg that is new or written to since it
// was read. As in the catalogue, the first readable track names the album.
// A read that fails without one readable track is not kept, so the next
// pass tries again: the drive may be gone only for a moment. A folder with a
// pipe or the like is kept without names: it stays so until it changes.
func (s *Service) readBootleg(unit model.Found) error {
	if kept, ok := s.asRead(unit); ok {
		return kept.err
	}
	// A broken file is an error, with the tracks all read nonetheless.
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: unit.Folder})
	if err != nil {
		slog.Warn("read the tags of a bootleg", "folder", unit.Folder, "err", err)
	}

	i := slices.IndexFunc(found.Tracks, func(t model.Track) bool { return t.Problem == "" })
	odd := errors.As(err, new(*scan.OddError))
	if i < 0 && err != nil && !odd {
		return err
	}

	read := bootleg{unit: unit, sound: model.SoundOf(found.Tracks, 0), err: err}
	if i >= 0 {
		tags := found.Tracks[i].Tags
		artist := wrkit.Get(tags, model.TagAlbumArtist)
		if artist == "" {
			artist = wrkit.Get(tags, model.TagArtist)
		}
		read.names = model.Candidate{Artist: artist, OtherArtist: wrkit.Get(tags, model.TagAlbumArtistCredit), Title: wrkit.Get(tags, model.TagAlbum)}
	}

	s.bootlegs.mu.Lock()
	defer s.bootlegs.mu.Unlock()

	if s.bootlegs.by == nil {
		s.bootlegs.by = map[string]bootleg{}
	}
	s.bootlegs.by[unit.Folder] = read
	return err
}

// asRead is what was read of a bootleg, if the folder still holds that.
func (s *Service) asRead(unit model.Found) (bootleg, bool) {
	s.bootlegs.mu.Lock()
	defer s.bootlegs.mu.Unlock()

	read, ok := s.bootlegs.by[unit.Folder]
	return read, ok && same(read.unit, unit)
}

// forget drops what was read, or could not be, and what was told of folders
// that are gone from the inbox; one that cannot be seen now stays.
func (s *Service) forget(current map[string]model.Found, shut model.ShutSet) {
	gone := func(folder string) bool {
		_, ok := current[folder]
		return !ok && !shut.Touches(folder)
	}

	// Another album under the name later is not told of a kept ask.
	s.dropped.Range(func(folder, _ any) bool {
		if gone(folder.(string)) {
			s.dropped.Delete(folder)
		}
		return true
	})

	s.bootlegs.mu.Lock()
	defer s.bootlegs.mu.Unlock()
	maps.DeleteFunc(s.bootlegs.by, func(folder string, _ bootleg) bool { return gone(folder) })

	s.misread.mu.Lock()
	defer s.misread.mu.Unlock()
	maps.DeleteFunc(s.misread.by, func(folder string, _ attempt) bool { return gone(folder) })
}

// recall gives the row of a bootleg what its files say, for the comparison
// with the library (E-10).
func (s *Service) recall(r *Result) {
	if !r.Bootleg {
		return
	}
	read, ok := s.asRead(r.Found)
	if !ok {
		return
	}
	r.tagged, r.Sound = read.names, read.sound
}
