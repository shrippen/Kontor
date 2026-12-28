package library

import (
	"cmp"
	"errors"
	"slices"

	"kontor/internal/checks"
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
var ErrSharedValue = model.Unavailable("the discs of this album are written together: use the loudness page, and compute it anew if it is not there")

// ErrOtherDisc keeps a disc from counting as written in the run.
var ErrOtherDisc = model.Unavailable("another disc of the album could not be written")

// together are the previews that are written all or none.
type together struct {
	planned []int64
	folders []string        // of planned
	before  made            // the changes made before a restart
	done    map[int64]error // by preview, once written
}

// AskLoudWrite queues writing every preview of the last run, as one run over
// many albums, so that all are taken back at once.
func (s *Service) AskLoudWrite() error { return s.askLoudWrite(everyAlbum) }

// AskLoudSample queues writing the previews of the first albums.
func (s *Service) AskLoudSample() error { return s.askLoudWrite(sampleOnly) }

// CanLoudSample says whether a sample of the previews can be written: there are
// more albums than it, and none waits already.
func (s *Service) CanLoudSample() bool {
	whole, _ := s.readyDiscs()
	in, _ := sampleOf(whole.folders())
	return in != nil && s.many != nil && s.Many().Remaining.Albums == 0
}

// LoudSampleWaits says whether no sample of the previews is offered only as the
// rest of one waits.
func (s *Service) LoudSampleWaits() bool {
	whole, _ := s.readyDiscs()
	in, _ := sampleOf(whole.folders())
	return in != nil && s.many != nil && s.Many().Remaining.Albums > 0
}

// readyDiscs are the previews that wait, and how the page lists their albums.
func (s *Service) readyDiscs() (toWrite, func(string) Tried) {
	out := toWrite{purpose: ForLoud}
	wholes := map[string]int{}
	named := map[string]Tried{}
	for _, album := range s.LoudStatus().Albums {
		if album.State != LoudReady {
			continue
		}
		whole, there := wholes[album.whole]
		if album.whole == "" || !there {
			whole = len(out.discs)
		}
		if album.whole != "" {
			wholes[album.whole] = whole
		}
		out.discs = append(out.discs, keptDisc{Folder: []byte(album.Folder), Planned: album.Change, Whole: whole})
		named[album.Folder] = Tried{Folder: []byte(album.Folder), Title: album.Title}
	}
	return out, func(folder string) Tried { return named[folder] }
}

func (s *Service) askLoudWrite(how share) error {
	if !s.CanLoud() || !s.canRun() {
		return ErrReadOnly
	}
	if s.loudBusy() {
		return ErrLoudBusy
	}
	whole, named := s.readyDiscs()
	if len(whole.discs) == 0 {
		return ErrNoLoud
	}

	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.queue.Busy(askRun, "") {
		return ErrBusy
	}
	var rest *remainder
	if how == sampleOnly {
		// One rest is kept: a second click would else try the next albums, and
		// that of another sample would be lost.
		ok := m.rest == nil
		if ok {
			whole, rest, ok = whole.trial(named)
		}
		if !ok {
			return ErrNoEdit
		}
	}
	// Writing all leaves what another sample left.
	if how == everyAlbum && m.rest != nil && m.rest.Purpose != ForLoud {
		rest = m.rest
	}
	run, err := m.log.NextRun()
	if err != nil {
		return err
	}
	m.queue.Stop(askPlan, "")
	m.plans++
	if how == sampleOnly {
		rest.ID = m.plans
	}
	return s.startWrite(whole, run, rest)
}

// startLoud queues writing previews of loudness; the caller holds m.mu.
func (s *Service) startLoud(p toWrite, run int64) error {
	s.noteLoud(func(now *LoudRun) { now.Done, now.Total, now.Err = 0, len(p.discs), nil })
	return s.startKept(keptRun{Purpose: ForLoud, Run: run, Discs: p.discs, Tried: p.tried})
}

// loudTasks write the previews of loudness, the discs of a whole together.
func (s *Service) loudTasks(kept keptRun, before made) []task {
	wholes := map[int]*together{}
	for _, disc := range kept.Discs {
		if wholes[disc.Whole] == nil {
			wholes[disc.Whole] = &together{before: before}
		}
		whole := wholes[disc.Whole]
		whole.planned, whole.folders = append(whole.planned, disc.Planned), append(whole.folders, string(disc.Folder))
	}

	var out []task
	for _, disc := range kept.Discs {
		whole := wholes[disc.Whole]
		out = append(out, task{folder: string(disc.Folder), do: func() error { return s.writeLoud(whole, disc.Planned, kept.Run) }})
	}
	return out
}

// showLoud puts the previews a run goes on writing on the loudness page again.
func (s *Service) showLoud(discs []keptDisc) {
	run := LoudRun{Total: len(discs)}
	wholes := map[int]string{}
	for _, disc := range discs {
		folder := string(disc.Folder)
		if _, ok := wholes[disc.Whole]; !ok {
			wholes[disc.Whole] = folder
		}
		title := folder
		if entry, err := s.albums.Entry(folder); err == nil {
			title = entry.Album.HistoryName()
		}
		run.Albums = append(run.Albums, LoudAlbum{Folder: folder, Title: title, State: LoudReady, Change: disc.Planned, whole: wholes[disc.Whole]})
	}
	s.setLoud(run)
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

// mayFromPage is mayWrite for the page of an edit, which the last run tells
// more.
func (s *Service) mayFromPage(planned model.Change) error {
	if s.sharesValue(planned.ID) {
		return ErrSharedValue
	}
	return s.mayWrite(planned)
}

// mayWrite refuses a preview that gives one disc the value of its album,
// unless the run that writes the discs together applies it: whoever else has
// it carried out, as "kontor apply" or the page after a restart, would write
// it alone (Z-04).
func (s *Service) mayWrite(planned model.Change) error {
	if planned.Kind != model.ChangeEdit || !setsAlbumGain(planned) || planned.ID == s.loud.writing.Load() {
		return nil
	}
	folders, err := s.albums.Folders()
	if err != nil {
		return err
	}
	for _, group := range checks.Together(folders) {
		if len(group.Folders) > 1 && slices.Contains(group.Folders, planned.Folder) {
			return s.mayAlone(group)
		}
	}
	return nil
}

// mayAlone refuses a value for one of these folders, unless it is not sure that
// they are one album: then the run gives them no value of the album either.
func (s *Service) mayAlone(group checks.Parts) error {
	entries := make([]model.Entry, len(group.Folders))
	for i, folder := range group.Folders {
		var err error
		if entries[i], err = s.albums.Entry(folder); err != nil {
			return err
		}
	}
	if group.Unclear(entries) || checks.Whole(entries) == checks.DoubtUnclear {
		return nil
	}
	return ErrSharedValue
}

// writeLoud writes a preview with all that go with it, when its first task
// comes, and tells how its own ended. A disk that is gone or full ends the run.
func (s *Service) writeLoud(whole *together, planned, run int64) error {
	if whole.done == nil {
		before, err := whole.before()
		if err != nil {
			return err
		}
		whole.done = s.writeTogether(whole, run, before)
	}
	return whole.done[planned]
}

// writeTogether writes all of the previews or takes back what it wrote, and
// notes how each album ended. A disc written before a restart, in before by its
// folder, is not written again.
func (s *Service) writeTogether(whole *together, run int64, before map[string]model.Change) map[int64]error {
	if slices.ContainsFunc(whole.folders, func(f string) bool { return before[f].State == model.StateUndone }) {
		return s.leaveRest(whole, before)
	}
	planned, out := whole.planned, map[int64]error{}
	var made []int64 // the changes applied, in the order of planned
	for i, one := range planned {
		id, err := before[whole.folders[i]].ID, error(nil)
		if id == 0 {
			id, err = s.applyIn(one, run)
		}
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

// leaveRest writes no disc of a whole of which one was taken back before a
// restart: it would be written anew, or the shared value by half. Those that
// have a change are done.
func (s *Service) leaveRest(whole *together, before map[string]model.Change) map[int64]error {
	out := map[int64]error{}
	for i, one := range whole.planned {
		if had, done := before[whole.folders[i]]; done {
			out[one] = nil
			s.noteWritten(one, had.ID, "", nil)
			if had.State == model.StateUndone {
				s.noteUndone(had.ID)
			}
			continue
		}
		out[one] = ErrOtherDisc
		s.noteWritten(one, 0, otherHeld, ErrOtherDisc)
	}
	return out
}

// noteUndone tells an album written before as taken back.
func (s *Service) noteUndone(made int64) {
	s.noteLoud(func(run *LoudRun) {
		if i := slices.IndexFunc(run.Albums, func(a LoudAlbum) bool { return a.Change == made }); i >= 0 {
			run.Albums[i].State = LoudUndone
		}
	})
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

	s.loud.writing.Store(stored.ID)
	defer s.loud.writing.Store(0)
	return stored.ID, s.written(stored.ID, s.edits.changes.Apply(stored.ID))
}
