package library

import (
	"cmp"
	"errors"
	"slices"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// LoudOther is what another disc of an album did to the writing of one; the
// texts are loud.other.<other>.
type LoudOther string

const (
	otherHeld LoudOther = "held" // not written, as another could not be
	otherLeft LoudOther = "left" // written and not to be undone, though another is not
)

// ErrSharedValue keeps one disc from being written without the others.
var ErrSharedValue = model.Unavailable("the discs of this album are written together: use the loudness page")

// ErrOtherDisc keeps a disc from counting as written in the run.
var ErrOtherDisc = model.Unavailable("another disc of the album could not be written")

// together are the previews that are written all or none.
type together struct {
	planned []int64
	done    map[int64]error // by preview, once written
}

// AskLoudWrite queues writing every preview of the last run, as one run over
// many albums, so that all are taken back at once.
func (s *Service) AskLoudWrite() error {
	if !s.CanLoud() {
		return ErrReadOnly
	}
	if s.loudBusy() {
		return ErrLoudBusy
	}
	var tasks []Task
	wholes := map[string]*together{}
	for _, album := range s.LoudStatus().Albums {
		if album.State != LoudReady {
			continue
		}
		planned, whole := album.Change, &together{}
		if album.whole != "" {
			if wholes[album.whole] == nil {
				wholes[album.whole] = whole
			}
			whole = wholes[album.whole]
		}
		whole.planned = append(whole.planned, planned)
		tasks = append(tasks, Task{Folder: album.Folder, Do: func(run int64) error { return s.writeLoud(whole, planned, run) }})
	}
	if len(tasks) == 0 {
		return ErrNoLoud
	}
	s.noteLoud(func(run *LoudRun) { run.Done, run.Total, run.Err = 0, len(tasks), nil })
	return s.AskTasks(ForLoud, tasks)
}

// sharesValue says whether a preview waits to be written with others of the
// same album. The last run knows; after a restart nothing does.
func (s *Service) sharesValue(planned int64) bool {
	albums := s.LoudStatus().Albums
	i := slices.IndexFunc(albums, func(a LoudAlbum) bool { return a.Change == planned && a.State == LoudReady })
	if i < 0 || albums[i].whole == "" {
		return false
	}
	return slices.ContainsFunc(albums, func(a LoudAlbum) bool {
		return a.Change != planned && a.State == LoudReady && a.whole == albums[i].whole
	})
}

// writeLoud writes a preview with all that go with it, when its first task
// comes, and tells how its own ended. A disk that is gone or full ends the run.
func (s *Service) writeLoud(whole *together, planned, run int64) error {
	if whole.done == nil {
		whole.done = s.writeTogether(whole.planned, run)
	}
	return whole.done[planned]
}

// writeTogether writes all of the previews or takes back what it wrote, and
// notes how each album ended.
func (s *Service) writeTogether(planned []int64, run int64) map[int64]error {
	out := map[int64]error{}
	var made []int64 // the changes applied, in the order of planned
	for _, one := range planned {
		id, err := s.applyIn(one, run)
		// Written but not read since is written all the same.
		if err != nil && !errors.Is(err, ErrUnread) {
			out[one] = err
			break
		}
		made, out[one] = append(made, id), err
		s.noteWritten(one, id, "", nil)
	}
	if len(made) == len(planned) {
		return out
	}

	failed := planned[len(made)]
	if change.Unwritable(out[failed]) {
		s.endLoud(out[failed])
	}
	s.noteWritten(failed, 0, "", out[failed])
	for i, one := range slices.Backward(planned) {
		switch {
		case i < len(made):
			s.undoLoud(one, made[i], out)
		case i > len(made):
			out[one] = ErrOtherDisc
			s.noteWritten(one, 0, otherHeld, ErrOtherDisc)
		}
	}
	return out
}

// undoLoud takes a disc back that was written before another failed.
func (s *Service) undoLoud(planned, made int64, out map[int64]error) {
	out[planned] = ErrOtherDisc
	if _, err := s.edits.changes.Undo(made); err != nil {
		s.noteLoud(func(run *LoudRun) {
			if i := slices.IndexFunc(run.Albums, func(a LoudAlbum) bool { return a.Change == made }); i >= 0 {
				run.Albums[i].Other = otherLeft
			}
		})
		return
	}
	s.noteLoud(func(run *LoudRun) {
		if i := slices.IndexFunc(run.Albums, func(a LoudAlbum) bool { return a.Change == made }); i >= 0 {
			run.Albums[i].State, run.Albums[i].Other = LoudFailed, otherHeld
		}
	})
}

// noteWritten keeps how writing the preview of an album ended.
func (s *Service) noteWritten(planned, id int64, other LoudOther, failed error) {
	s.noteLoud(func(now *LoudRun) {
		i := slices.IndexFunc(now.Albums, func(a LoudAlbum) bool { return a.Change == planned })
		if i < 0 {
			return
		}
		now.Done++
		now.Albums[i].State, now.Albums[i].Change = LoudWritten, cmp.Or(id, planned)
		now.Albums[i].Other = other
		if failed == nil {
			return
		}
		now.Albums[i].State = LoudFailed
		// What held it back is told in words of its own.
		if other == "" {
			now.Albums[i].Failed = failed
		}
	})
}

// applyIn applies a preview as a change of a run: it is stored once more,
// with the number, and checked against the files again.
func (s *Service) applyIn(planned, run int64) (int64, error) {
	wanted, err := s.edits.changes.Get(planned)
	if err != nil {
		return 0, err
	}
	wanted.Run = run
	stored, err := s.edits.changes.Preview(wanted, model.OriginOwner)
	if err != nil {
		return 0, err
	}
	return stored.ID, s.written(stored.ID, s.edits.changes.Apply(stored.ID))
}
