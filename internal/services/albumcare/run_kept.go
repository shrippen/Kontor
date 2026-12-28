package albumcare

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"kontor/internal/model"
)

// A run over many albums outlives a restart: the journal keeps what each album
// is to get, the history which albums have it. Back after a restart the run
// takes its number and goes through all of them again; one that has a change of
// the run is done, taken back or not. A move keeps its own (move_run.go).

// errNoTasker means tasks came with Data that nobody makes them from.
var errNoTasker = errors.New("nothing makes these tasks")

// keptRun is a run as the journal keeps it; one of Albums, Discs, Tasks, Twice
// and Back says what it does. Folder and file names are bytes: they need not be
// UTF-8.
type keptRun struct {
	Purpose   Purpose     `json:"purpose"`
	Run       int64       `json:"run"`
	Unchanged int         `json:"unchanged,omitempty"`
	Moved     int         `json:"moved,omitempty"`
	Movable   [][]byte    `json:"movable,omitempty"`
	Apart     bool        `json:"apart,omitempty"` // see many.apart
	Albums    []keptAlbum `json:"albums,omitempty"`
	Discs     []keptDisc  `json:"discs,omitempty"`
	Tasks     []keptTask  `json:"tasks,omitempty"`
	Back      []keptBack  `json:"back,omitempty"`
	Twice     []keptTwice `json:"twice,omitempty"`
	Tried     []Tried     `json:"tried,omitempty"` // of a sample
}

// keptTwice is an album to remove, and the one that stays.
type keptTwice struct {
	Title      string   `json:"title"`
	Album      []byte   `json:"album"` // the folder of the album that goes
	Gone       [][]byte `json:"gone"`  // what is taken, see Side.Goes
	GoneStamp  string   `json:"gone_stamp"`
	Stays      [][]byte `json:"stays"`
	StaysDiscs [][]byte `json:"stays_discs"` // the folders of its album
	StaysStamp string   `json:"stays_stamp"`
}

// keptAlbum is an album of a preview of tags.
type keptAlbum struct {
	Folder []byte     `json:"folder"`
	Stamp  string     `json:"stamp"`
	Tags   []keptTags `json:"tags"`
}

type keptTags struct {
	File []byte     `json:"file"`
	Tags model.Tags `json:"tags"`
}

// keptDisc is a preview of loudness; those of one Whole are written together.
type keptDisc struct {
	Folder  []byte `json:"folder"`
	Planned int64  `json:"planned"`
	Whole   int    `json:"whole"`
}

// keptTask is a Task of another service.
type keptTask struct {
	Folder []byte `json:"folder"`
	Data   []byte `json:"data"`
}

// keptBack is a change to take back.
type keptBack struct {
	ID     int64  `json:"id"`
	Folder []byte `json:"folder"`
}

// made are the changes of a run, those taken back too, the newest by folder, as
// they were when first asked for: those made before a restart.
type made func() (map[string]model.Change, error)

func (s *Service) madeBy(run int64) made {
	return sync.OnceValues(func() (map[string]model.Change, error) {
		done, err := s.many.log.DoneOfRun(run)
		out := make(map[string]model.Change, len(done))
		for _, one := range slices.Backward(done) {
			out[one.Folder] = one
		}
		return out, err
	})
}

// unless does nothing for a folder that has a change of the run.
func unless(before made, folder string, do func() error) func() error {
	return func() error {
		changes, err := before()
		if err != nil {
			return err
		}
		if _, done := changes[folder]; done {
			return nil
		}
		return do()
	}
}

// tasksOf are the tasks of a run, asked for now or back after a restart.
func (s *Service) tasksOf(kept keptRun) ([]task, error) {
	if kept.Back != nil {
		return s.backTasks(kept), nil
	}
	before := s.madeBy(kept.Run)
	if kept.Discs != nil {
		return s.loudTasks(kept, before), nil
	}
	if kept.Twice != nil {
		return s.removeTasks(kept, before), nil
	}

	of := s.taskers[kept.Purpose]
	if of == nil && len(kept.Tasks) > 0 {
		return nil, errNoTasker
	}
	out := s.albumTasks(kept, before)
	for _, one := range kept.Tasks {
		folder := string(one.Folder)
		do := of(folder, one.Data)
		out = append(out, task{folder: folder, do: unless(before, folder, func() error { return do(kept.Run) })})
	}
	return out, nil
}

// albumTasks write the albums of a preview of tags.
func (s *Service) albumTasks(kept keptRun, before made) (out []task) {
	for _, one := range kept.Albums {
		album := Planned{Folder: string(one.Folder), stamp: one.Stamp, tags: map[string]model.Tags{}}
		for _, file := range one.Tags {
			album.tags[string(file.File)] = file.Tags
		}
		out = append(out, task{folder: album.Folder, do: unless(before, album.Folder, s.writing(album, kept))})
	}
	return out
}

// writing writes one album of a run; the genre rules heed a protection set
// since the preview.
func (s *Service) writing(album Planned, kept keptRun) func() error {
	if kept.Purpose == ForGenres {
		return s.unlessKept(album.Folder, s.writingAsShown(album, kept.Run))
	}
	return s.writingAsShown(album, kept.Run)
}

func (s *Service) writingAsShown(album Planned, run int64) func() error {
	return func() error { return s.lib.WriteShown(album.Folder, album.stamp, album.tags, run) }
}

// albumKept is a previewed album as the journal keeps it.
func albumKept(one Planned) keptAlbum {
	out := keptAlbum{Folder: []byte(one.Folder), Stamp: one.stamp}
	for file, tags := range one.tags {
		out.Tags = append(out.Tags, keptTags{File: []byte(file), Tags: tags})
	}
	return out
}

// now is what the page shows while the run goes on.
func (k keptRun) now() Many {
	out := Many{Purpose: k.Purpose, Run: k.Run, Unchanged: k.Unchanged, Moved: k.Moved, Tried: k.Tried}
	for _, folder := range k.Movable {
		out.Movable = append(out.Movable, string(folder))
	}
	return out
}

// startKept queues a run that outlives a restart; the caller holds m.mu.
func (s *Service) startKept(kept keptRun) error {
	tasks, err := s.tasksOf(kept)
	if err != nil {
		return err
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return s.startRun(kept.now(), tasks, data)
}

// comeBack is a run the journal held: it is shown as running again.
func (s *Service) comeBack(_ string, kept keptRun) func(context.Context) error {
	tasks, err := s.tasksOf(kept)
	if err != nil {
		return func(context.Context) error { return err }
	}

	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	now := kept.now()
	now.Stage, now.Total = StageRunning, len(tasks)
	s.many.started(now, tasks)
	s.many.apart = kept.Apart
	if kept.Discs != nil {
		s.showLoud(kept.Discs)
	}
	return s.runRun(tasks)
}

// taskers make the tasks of other services, by why the run is made.
type taskers map[Purpose]func(folder string, data []byte) func(run int64) error

// UseTasks tells how a Task of another service with Data is made: by it the
// tasks of a run come back after a restart. Call it before the runs are
// restored. Without a library (nil) there are no runs.
func (s *Service) UseTasks(why Purpose, of func(folder string, data []byte) func(run int64) error) {
	if s == nil {
		return
	}
	if s.taskers == nil {
		s.taskers = taskers{}
	}
	s.taskers[why] = of
}

// backTasks take back what of the kept changes still stands once the run begins:
// when it comes back after a restart, the repair may not be over.
func (s *Service) backTasks(kept keptRun) []task {
	standing := sync.OnceValues(func() (map[int64]*tie, error) { return s.standing(kept) })
	tasks := make([]task, 0, len(kept.Back))
	for _, one := range kept.Back {
		tasks = append(tasks, task{folder: string(one.Folder), do: func() error {
			ties, err := standing()
			if err != nil {
				return err
			}
			tie, there := ties[one.ID]
			if !there {
				return nil // taken back before a restart
			}
			if err := s.mayBack(tie, one.ID); err != nil {
				return err
			}
			return s.edits.changes.UndoUnlessDone(one.ID)
		}})
	}
	return tasks
}

// standing are the kept changes that stand, with the discs each belongs to, or
// nil.
func (s *Service) standing(kept keptRun) (map[int64]*tie, error) {
	all, err := s.many.log.OfRun(kept.Run)
	if err != nil {
		return nil, err
	}
	wanted := map[int64]bool{}
	for _, one := range kept.Back {
		wanted[one.ID] = true
	}
	stand := slices.DeleteFunc(all, func(c model.Change) bool { return !wanted[c.ID] })
	ties, err := s.discTies(stand)
	if err != nil {
		return nil, err
	}
	out := map[int64]*tie{}
	for _, one := range stand {
		out[one.ID] = ties[one.ID]
	}
	return out, nil
}
