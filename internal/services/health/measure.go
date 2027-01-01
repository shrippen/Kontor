package health

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
)

// measured is what a probe of one folder found.
type measured struct {
	path  string
	state model.PlaceState
	room  files.Room
}

// Measure looks at the disks, the backup and once a day at the trash. A disk
// that does not answer holds it up for patience only.
func (s *Service) Measure(ctx context.Context) error {
	found := s.probeAll(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	defer func() {
		at := s.now()
		s.measured.Store(&at)
	}()

	var places []model.HealthPlace
	var errs []error
	for _, p := range s.parts.Places {
		m := found[p.Path]
		places = append(places, model.HealthPlace{Name: p.name(), State: m.state, Disk: m.room.Disk, Free: m.room.Free, Memory: m.room.Memory})
		if m.state == model.PlaceOK {
			errs = append(errs, s.parts.Store.SetDay(freePrefix+p.name(), s.today(), m.room.Free))
		}
		if m.state == model.PlaceOK && p.Kind == KindTrash {
			errs = append(errs, s.sizeTrash(ctx, p))
		}
	}
	errs = append(errs, s.parts.Store.SetPlaces(places), s.noteBackup(backupNote, s.parts.From.Backup), s.noteCopy(ctx),
		s.parts.Store.DropDays(s.now().AddDate(0, 0, -keptDays).Format(model.DateFormat)))
	return errors.Join(errs...)
}

// probeAll asks all folders at once, each path once. A probe still waiting
// from before is not asked again, so none pile up.
func (s *Service) probeAll(ctx context.Context) map[string]measured {
	out := map[string]measured{}
	answers := make(chan measured, len(s.parts.Places))
	open := 0
	for _, p := range s.parts.Places {
		if _, asked := out[p.Path]; asked {
			continue
		}
		out[p.Path] = measured{path: p.Path, state: model.PlaceSilent}
		if !s.claim(p.Path) {
			continue
		}
		open++
		go func() {
			defer s.release(p.Path)
			answers <- s.probe(p)
		}()
	}

	late := time.After(s.wait)
	for ; open > 0; open-- {
		select {
		case m := <-answers:
			out[m.path] = m
		case <-late:
			return out
		case <-ctx.Done():
			return out
		}
	}
	return out
}

// probe measures one folder. A trash not made yet lies on the disk above it, if
// that is there; any other folder that is not there is missing.
func (s *Service) probe(p Place) measured {
	out := measured{path: p.Path, state: model.PlaceFailed}
	is, err := files.Exists(p.Path)
	gone := err == nil && !is
	away := (gone || p.Kind != KindTrash) && p.Away != nil && p.Away()
	if gone && p.Kind != KindTrash || away {
		out.state = model.PlaceMissing
		return out
	}
	room, err := s.room(p.Path)
	if err != nil {
		warn("measure a disk", err)
		return out
	}
	out.state, out.room = model.PlaceOK, room
	return out
}

// claim marks a path as being looked at; false: it is already.
func (s *Service) claim(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[path] {
		return false
	}
	s.busy[path] = true
	return true
}

func (s *Service) release(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, path)
}

// sizeTrash counts a trash once a day, beside the measuring: it takes long. The
// count is that of services/change, which the page of the trash uses too; how
// many folders it could not read is kept beside it.
func (s *Service) sizeTrash(ctx context.Context, p Place) error {
	name, day := trashPrefix+p.name(), s.today()
	days, err := s.parts.Store.Days(name)
	if err != nil || len(days) > 0 && days[len(days)-1].Day == day {
		return err
	}
	key := trashPrefix + p.Path // beside the probe of the same folder
	if !s.claim(key) {
		return nil
	}

	s.sizing.Add(1)
	go func() {
		defer s.sizing.Done()
		defer s.release(key)

		size, shut, err := s.parts.From.Trash(ctx, p.Library)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.Join(s.parts.Store.SetNote(shutPrefix+p.name(), int64(shut)), s.parts.Store.SetDay(name, day, size))
		}
		warn("count the trash", err)
	}()
	return nil
}

// noteCopy is noteBackup for the second folder. Its disk may not answer: it has
// the time of a probe, and is not asked again until it did.
func (s *Service) noteCopy(ctx context.Context) error {
	if s.parts.From.Copy == nil || !s.claim(copyNote) {
		return nil
	}
	done := make(chan error, 1)
	go func() {
		defer s.release(copyNote)
		done <- s.noteBackup(copyNote, s.parts.From.Copy)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(s.wait):
	case <-ctx.Done():
	}
	return nil
}

// noteBackup keeps the age of the newest copy in a folder. One that is gone, as
// its disk is not mounted, leaves the last age: that grows old by itself.
func (s *Service) noteBackup(name string, newest func() (time.Time, error)) error {
	at, err := newest()
	if err != nil {
		return err
	}
	if known, _, err := s.parts.Store.Note(name); err != nil || at.IsZero() && known != 0 {
		return err
	}
	var unix int64
	if !at.IsZero() {
		unix = at.Unix()
	}
	return s.parts.Store.SetNote(name, unix)
}

// warn logs what nobody is waiting for.
func warn(what string, err error) {
	if err != nil {
		slog.Warn(what, "err", err)
	}
}
