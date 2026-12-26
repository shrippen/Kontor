package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Loudness of albums that are in the library (Z-04), one or many at once. The
// files are only read until the owner has seen the previews:
//
//	AskLoudness ─► measure queue: decode each track ─► one tag edit per album, planned
//	AskLoudWrite ─► the run over many albums (T-01) ─► apply each, taken back as one

const runMeasure jobs.Kind = "library.loudness"

var (
	// ErrLoudBusy means a run is going on.
	ErrLoudBusy = model.Unavailable("the loudness of other albums is being worked on")
	// ErrNoLoud means there is nothing to measure or to write.
	ErrNoLoud = model.BadInput("no album to work on")
)

// Meter decodes an audio file once and tells its loudness.
type Meter interface {
	Measure(ctx context.Context, file string) (model.Loudness, error)
}

// LoudState says where an album of a run stands.
type LoudState string

const (
	LoudWaiting LoudState = "waiting" // not measured yet
	LoudReady   LoudState = "ready"   // the preview waits for the owner
	LoudSame    LoudState = "same"    // its tags are right already
	LoudWritten LoudState = "written"
	LoudFailed  LoudState = "failed"
)

// LoudAlbum is one album of a run.
type LoudAlbum struct {
	Folder, Title string
	State         LoudState
	Change        int64    // the preview, or 0
	Unread        []string // files ffmpeg cannot decode: no value of the album
	Failed        error
}

// LoudRun is the last run over the loudness of albums. It is gone after a
// restart; its previews and changes are not.
type LoudRun struct {
	Measuring, Writing bool
	Done, Total        int // tracks measured, or albums written
	Albums             []LoudAlbum
	Err                error // why the run ended early
}

// Count is how many albums are in a state.
func (r LoudRun) Count(state LoudState) int {
	out := 0
	for _, a := range r.Albums {
		if a.State == state {
			out++
		}
	}
	return out
}

// loud is what recomputing loudness needs; without a meter it is off.
type loud struct {
	meter  Meter
	target float64 // of ReplayGain, in LUFS
	rules  plan.TagRules
	queue  *jobs.Queue // measuring takes long and delays no change

	mu  sync.Mutex // guards now
	now LoudRun
}

// UseMeter lets the owner recompute loudness. Call it before the pages are
// served, after UseChanges; queue serves the measuring.
func (s *Service) UseMeter(meter Meter, target float64, rules plan.TagRules, queue *jobs.Queue) {
	s.loud.meter, s.loud.target, s.loud.rules, s.loud.queue = meter, target, rules, queue
}

// CanLoud says whether loudness can be recomputed now.
func (s *Service) CanLoud() bool {
	return s.loud.meter != nil && s.edits.queue != nil && s.edits.queue.Serving()
}

// LoudStatus says where the last run stands.
func (s *Service) LoudStatus() LoudRun {
	if s.loud.meter == nil {
		return LoudRun{}
	}
	// First the queues: a run that ends now has counted all.
	measuring, writing := s.loud.queue.Busy(runMeasure, ""), s.writingLoud()

	s.loud.mu.Lock()
	defer s.loud.mu.Unlock()
	out := s.loud.now
	out.Albums = slices.Clone(out.Albums)
	out.Measuring, out.Writing = measuring, writing
	return out
}

func (s *Service) writingLoud() bool {
	return s.many != nil && s.many.queue.Busy(askRun, "") && s.Many().Purpose == ForLoud
}

func (s *Service) loudBusy() bool { return s.loud.queue.Busy(runMeasure, "") || s.writingLoud() }

// AskLoudness queues measuring the albums in these folders.
func (s *Service) AskLoudness(folders []string) error {
	if !s.CanLoud() {
		return ErrReadOnly
	}
	if s.loudBusy() {
		return ErrLoudBusy
	}
	folders = slices.Compact(slices.Sorted(slices.Values(folders)))
	if len(folders) == 0 {
		return ErrNoLoud
	}

	run := LoudRun{}
	for _, folder := range folders {
		entry, err := s.albums.Entry(folder)
		if err != nil {
			return err
		}
		run.Total += len(entry.Tracks)
		run.Albums = append(run.Albums, LoudAlbum{Folder: folder, Title: titleOf(entry.Album), State: LoudWaiting})
	}
	s.setLoud(run)
	return s.loud.queue.Add(jobs.Job{Kind: runMeasure, Run: func(ctx context.Context) error {
		return s.measureAll(ctx, folders)
	}})
}

// AskAllLoudness measures every album that lacks loudness tags.
func (s *Service) AskAllLoudness() error {
	folders, err := s.albums.Loudless()
	if err != nil {
		return err
	}
	return s.AskLoudness(folders)
}

// StopLoudness ends the run; a change that is being written is finished.
func (s *Service) StopLoudness() {
	if s.loud.meter == nil {
		return
	}
	s.loud.queue.Stop(runMeasure, "")
	if s.writingLoud() {
		s.StopRun()
	}
}

func (s *Service) setLoud(run LoudRun) {
	s.loud.mu.Lock()
	defer s.loud.mu.Unlock()
	s.loud.now = run
}

// noteLoud changes the run under its lock.
func (s *Service) noteLoud(change func(*LoudRun)) {
	s.loud.mu.Lock()
	defer s.loud.mu.Unlock()
	change(&s.loud.now)
}

// measureAll measures one album after the other. Only a failure of ffmpeg
// itself ends the run; what is wrong with an album stays with that album.
func (s *Service) measureAll(ctx context.Context, folders []string) error {
	for i, folder := range folders {
		album, err := s.measureAlbum(ctx, folder)
		if ctx.Err() != nil {
			return nil // stopped
		}
		var broken *meterError
		if errors.As(err, &broken) {
			return s.endLoud(err)
		}
		if err != nil {
			album.State, album.Failed = LoudFailed, err
		}
		s.noteLoud(func(run *LoudRun) {
			album.Folder, album.Title = run.Albums[i].Folder, run.Albums[i].Title
			run.Albums[i] = album
		})
	}
	return nil
}

func (s *Service) endLoud(err error) error {
	s.noteLoud(func(run *LoudRun) { run.Err = err })
	return err
}

// meterError is a failure of the program, not of a file.
type meterError struct{ err error }

func (e *meterError) Error() string { return e.err.Error() }
func (e *meterError) Unwrap() error { return e.err }

// measureAlbum plans the tag edit that gives an album its values.
func (s *Service) measureAlbum(ctx context.Context, folder string) (LoudAlbum, error) {
	out := LoudAlbum{State: LoudSame}
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return out, err
	}
	entry := checks.Entry(found)

	tracks := make([]model.Track, len(entry.Tracks))
	measured := make([]model.Loudness, len(entry.Tracks))
	for i, row := range entry.Tracks {
		tracks[i] = row.Track
		if measured[i], err = s.measure(ctx, row.Track); err != nil {
			return out, err
		}
		if measured[i].Unknown {
			out.Unread = append(out.Unread, row.Name)
		}
		s.noteLoud(func(run *LoudRun) { run.Done++ })
	}

	var wishes []plan.Wish
	for i, tags := range plan.Loudness(tracks, measured, s.loud.target, plan.AlbumGains) {
		tags = s.loud.rules.Only(tracks[i].Tags, tags)
		if len(tags) == 0 {
			continue
		}
		sum, err := scan.SumAt(s.folders, tracks[i].Place)
		if err != nil {
			return out, err
		}
		wishes = append(wishes, plan.Wish{Track: tracks[i], Sum: sum, Tags: tags})
	}
	planned, err := plan.Edit(titleOf(entry.Album), folder, wishes, time.Now())
	if errors.Is(err, plan.ErrSame) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	stored, err := s.edits.changes.Preview(planned, model.OriginOwner)
	if err != nil {
		return out, err
	}
	out.State, out.Change = LoudReady, stored.ID
	return out, nil
}

// measure tells the loudness of a track; Unknown for one that cannot be read.
func (s *Service) measure(ctx context.Context, track model.Track) (model.Loudness, error) {
	if track.Problem != "" {
		return model.Loudness{Unknown: true}, nil
	}
	file, err := s.folders.Abs(track.Place)
	if err != nil {
		return model.Loudness{}, err
	}
	measured, err := s.loud.meter.Measure(ctx, file)
	if err != nil {
		return model.Loudness{}, &meterError{fmt.Errorf("listen to %s: %w", track.Place, err)}
	}
	return measured, nil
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
	for _, album := range s.LoudStatus().Albums {
		if album.State != LoudReady {
			continue
		}
		planned := album.Change
		tasks = append(tasks, Task{Folder: album.Folder, Do: func(run int64) error { return s.writeLoud(planned, run) }})
	}
	if len(tasks) == 0 {
		return ErrNoLoud
	}
	s.noteLoud(func(run *LoudRun) { run.Done, run.Total, run.Err = 0, len(tasks), nil })
	return s.AskTasks(ForLoud, tasks)
}

// writeLoud writes one preview of the last run and notes how the album ended.
// A disk that is gone or full ends the whole run.
func (s *Service) writeLoud(planned, run int64) error {
	id, err := s.applyIn(planned, run)
	if change.Unwritable(err) {
		return s.endLoud(err)
	}
	s.noteLoud(func(now *LoudRun) {
		now.Done++
		i := slices.IndexFunc(now.Albums, func(a LoudAlbum) bool { return a.Change == planned })
		if i < 0 {
			return
		}
		now.Albums[i].State, now.Albums[i].Change = LoudWritten, cmp.Or(id, planned)
		// Written but not read since is written all the same.
		if err != nil && !errors.Is(err, ErrUnread) {
			now.Albums[i].State, now.Albums[i].Failed = LoudFailed, err
		}
	})
	return err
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
