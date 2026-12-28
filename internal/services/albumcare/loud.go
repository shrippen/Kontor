package albumcare

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// Loudness of albums that are in the library (Z-04), one or many at once. The
// files are only read until the owner has seen the previews:
//
//	AskLoudness ─► measure queue: decode each track ─► one tag edit per folder, planned
//	AskLoudWrite ─► the run over many albums (T-01) ─► apply each, taken back as one
//
// The discs of an album (CD1, CD2) are measured together and get one value of
// the album (loud_measure.go); they are written all or none (loud_write.go).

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
	// LoudUnmeasured is a waiting one once nothing measures any more.
	LoudUnmeasured LoudState = "unmeasured"
	LoudReady      LoudState = "ready" // the preview waits for the owner
	LoudSame       LoudState = "same"  // its tags are right already
	LoudWritten    LoudState = "written"
	LoudFailed     LoudState = "failed"
	LoudUndone     LoudState = "undone" // written, and taken back before a restart
)

// LoudAlbum is one album of a run.
type LoudAlbum struct {
	Folder, Title string
	State         LoudState
	Change        int64        // the preview, or 0
	Unread        []string     // files ffmpeg cannot decode: no value of the album
	Only          checks.Doubt // why only its tracks get values
	Other         LoudOther    // what another disc of it did to its writing
	Failed        error

	whole string // the parts that share the value of the album are written together
}

// LoudRun is the last run over the loudness of albums. It is gone after a
// restart; its previews and changes are not.
type LoudRun struct {
	Measuring, Writing bool
	Done, Total        int // tracks measured, or albums written
	Albums             []LoudAlbum
	Err                error // why the run ended early

	left    []checks.Parts // not measured yet, the tail of Albums
	unheard int            // their tracks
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

	writing atomic.Int64 // the change the run applies now, see mayWrite

	mu  sync.Mutex // guards now
	now LoudRun
}

// UseMeter lets the owner recompute loudness. Call it before the pages are
// served, after UseChanges; queue serves the measuring.
func (s *Service) UseMeter(meter Meter, target float64, rules plan.TagRules, queue *jobs.Queue) {
	s.loud.meter, s.loud.target, s.loud.rules, s.loud.queue = meter, target, rules, queue
	s.lib.ProposeLoudness()
	jobs.ResumeData(queue, runMeasure, s.measureWork)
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
	if err := s.loud.queue.Err(runMeasure, ""); errors.Is(err, jobs.ErrGivenUp) {
		out.Err = err
	}
	for i := range out.Albums {
		if !measuring && out.Albums[i].State == LoudWaiting {
			out.Albums[i].State = LoudUnmeasured
		}
	}
	return out
}

func (s *Service) writingLoud() bool {
	return s.many != nil && s.many.queue.Busy(askRun, "") && s.Many().Purpose == ForLoud
}

func (s *Service) loudBusy() bool { return s.loud.queue.Busy(runMeasure, "") || s.writingLoud() }

// AskLoudness queues measuring the albums in these folders, each with all of
// its parts. It reads only the list of albums: the files are read in the run.
func (s *Service) AskLoudness(folders []string) error {
	if !s.CanLoud() {
		return library.ErrReadOnly
	}
	if s.loudBusy() {
		return ErrLoudBusy
	}
	if len(folders) == 0 {
		return ErrNoLoud
	}

	run, groups, err := s.planLoud(folders)
	if err != nil {
		return err
	}
	s.setLoud(run)
	s.dropLoudRest()
	return jobs.AddData(s.loud.queue, runMeasure, "", keptFolders(groups), s.measureWork)
}

// planLoud is the run over the albums in these folders, before any is heard.
func (s *Service) planLoud(folders []string) (LoudRun, []checks.Parts, error) {
	all, err := s.albums.All()
	if err != nil {
		return LoudRun{}, nil, err
	}
	albums := make(map[string]model.Album, len(all))
	for _, a := range all {
		albums[a.Folder] = a
	}
	wanted := make(map[string]bool, len(folders))
	for _, folder := range folders {
		if _, ok := albums[folder]; !ok {
			return LoudRun{}, nil, repos.ErrNoAlbum
		}
		wanted[folder] = true
	}

	run, groups := LoudRun{}, []checks.Parts{}
	for _, group := range checks.Together(slices.Collect(maps.Keys(albums))) {
		if !slices.ContainsFunc(group.Folders, func(f string) bool { return wanted[f] }) {
			continue
		}
		groups = append(groups, group)
		for _, folder := range group.Folders {
			run.Total += albums[folder].Tracks
			run.Albums = append(run.Albums, LoudAlbum{Folder: folder, Title: albums[folder].HistoryName(), State: LoudWaiting})
		}
	}
	run.left, run.unheard = groups, run.Total
	return run, groups, nil
}

// keptFolders is what the journal keeps of a measuring. Folder names are
// bytes: they need not be UTF-8.
func keptFolders(groups []checks.Parts) [][]byte {
	var out [][]byte
	for _, group := range groups {
		for _, folder := range group.Folders {
			out = append(out, []byte(folder))
		}
	}
	return out
}

// measureWork measures the albums of the run, asked now or before a restart.
// Back after one, all of them are heard again, as their values are kept in
// previews only; folders that went since are left out.
func (s *Service) measureWork(_ string, kept [][]byte) func(context.Context) error {
	return func(ctx context.Context) error {
		groups, err := s.shownLoud(kept)
		if err != nil {
			return s.endLoud(err)
		}
		return s.measureAll(ctx, groups)
	}
}

// shownLoud are the albums to measure: of the run that is shown, or of a new one
// after a restart.
func (s *Service) shownLoud(kept [][]byte) ([]checks.Parts, error) {
	s.loud.mu.Lock()
	left := s.loud.now.left
	s.loud.mu.Unlock()
	if left != nil {
		return left, nil
	}

	there, err := s.albums.Folders()
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, one := range kept {
		if slices.Contains(there, string(one)) {
			folders = append(folders, string(one))
		}
	}
	run, groups, err := s.planLoud(folders)
	if err != nil {
		return nil, err
	}
	s.setLoud(run)
	return groups, nil
}

// AskLoudRest queues what a run that ended early has not measured; what it
// measured stays in it.
func (s *Service) AskLoudRest() error {
	if !s.CanLoud() {
		return library.ErrReadOnly
	}
	if s.loudBusy() {
		return ErrLoudBusy
	}
	left := s.LoudStatus().left
	if len(left) == 0 {
		return ErrNoLoud
	}
	s.noteLoud(func(run *LoudRun) { run.Done, run.Total, run.Err = 0, run.unheard, nil })
	return jobs.AddData(s.loud.queue, runMeasure, "", keptFolders(left), s.measureWork)
}

// AskAllLoudness measures every album that lacks loudness tags.
func (s *Service) AskAllLoudness() error {
	folders, err := s.lib.Loudless()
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
