package albumcare

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

// The run of a move (S-03). What is to do is stored, so that a restart or a
// stop between two albums loses nothing:
//
//	AskRun ─► moves stored ─► job: per album: still as shown? ─► change
//	(AskSample stores those of the sample alone, see sample.go)
//	restart ─► Unfinished ─► AskContinue or DropUnfinished
//
// Each album is a change of its own with the number of the run; a change that a
// crash broke off is finished or taken back by the change service (O-6), and
// the whole run is taken back as any other (AskBack).

// Unfinished is a move that stopped before its last album.
type Unfinished struct {
	Run           int64
	Done, Waiting int
	Skipped       []Skip
}

// startMove stores a move of the preview and queues it; the caller holds m.mu.
// What p.held names is left out, and told.
func (s *Service) startMove(p toWrite, run int64) error {
	items := make([]model.Relocating, 0, len(p.moves))
	var tasks []task
	for i, move := range p.moves {
		item := model.Relocating{Run: run, Seq: i, Folder: move.Folder, Title: move.Title, Stamp: move.stamp, State: model.MoveWaiting}
		if other, held := p.held[move.Folder]; held {
			item.State, item.Why = model.MoveSkipped, string(skipSpelling)
			tasks = append(tasks, task{folder: move.Folder, do: func() error { return &leftOut{why: skipSpelling, other: other} }})
		}
		items = append(items, item)
	}
	if s.many.queue.Busy(askRun, "") {
		return ErrBusy
	}
	if err := s.many.log.SetMoves(items); err != nil {
		return err
	}
	return s.startRun(Many{Purpose: ForMove, Run: run, Unchanged: p.unchanged, Tried: p.tried}, append(tasks, s.moveTasks(items)...), nil)
}

// moveTasks are what is left of a move. The catalogue is read once for all,
// by the job.
func (s *Service) moveTasks(items []model.Relocating) []task {
	prepared := sync.OnceValues(s.newMover)
	var tasks []task
	for _, item := range items {
		if item.State != model.MoveWaiting {
			continue
		}
		tasks = append(tasks, task{folder: item.Folder, do: func() error {
			m, err := prepared()
			if err != nil {
				return err
			}
			return s.noted(item, s.moveOne(m, item))
		}})
	}
	return tasks
}

// noted stores how an album ended. Where nothing can be written, it waits.
func (s *Service) noted(item model.Relocating, err error) error {
	if change.Unwritable(err) {
		return err
	}
	state, why := model.MoveDone, ""
	if err != nil && !errors.Is(err, library.ErrUnread) {
		state, why = model.MoveSkipped, string(skipOf(item.Folder, err).Why)
	}
	return errors.Join(err, s.many.log.MarkMoved(item.Run, item.Seq, state, why))
}

// moveOne moves one album of the move, if it is still as the preview showed.
func (s *Service) moveOne(m *mover, item model.Relocating) error {
	// A crash may have come after the change and before the note.
	moved, err := s.many.log.MovedFrom(item.Run, item.Folder)
	if err != nil || moved {
		return err
	}

	ctx := context.Background()
	move, err := m.moveOf(ctx, item.Folder)
	if errors.Is(err, errInPlace) {
		return library.ErrStale
	}
	if err != nil {
		return err
	}
	if move.stamp != item.Stamp {
		return library.ErrStale
	}

	shifts, err := s.shiftsOf(m, move)
	if err != nil {
		return err
	}
	planned, err := plan.Relocate(move.Title, move.Folder, move.To, shifts)
	if err != nil {
		return err
	}
	planned.Run = item.Run
	planned, err = s.edits.changes.Preview(planned, model.OriginOwner)
	if err != nil {
		return err
	}
	return s.lib.Written(planned.ID, s.edits.changes.Apply(planned.ID))
}

// shiftsOf are the files of the move with their sums, and the pictures of the
// artist if this album is the last to leave his folder.
func (s *Service) shiftsOf(m *mover, move AlbumMove) ([]plan.Shift, error) {
	var out []plan.Shift
	add := func(from, to string) error {
		sum, err := scan.SumAt(s.folders, model.Place{Root: model.RootLibrary, Rel: from})
		out = append(out, plan.Shift{From: from, To: to, Sum: sum})
		return err
	}
	for _, f := range move.Files {
		if err := add(path.Join(move.Folder, f.From), path.Join(move.To, f.To)); err != nil {
			return nil, err
		}
	}

	names, err := s.leftAlone(m, move)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if err := add(path.Join(path.Dir(move.Folder), name), path.Join(path.Dir(move.To), name)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// leftAlone are the pictures of the artist to take along: no music is left in
// his folder once this album has gone.
func (s *Service) leftAlone(m *mover, move AlbumMove) ([]string, error) {
	take, err := m.takesPictures(move)
	if err != nil || !take {
		return nil, err
	}
	up := path.Dir(move.Folder)
	names, err := m.pictures(up)
	if err != nil || len(names) == 0 {
		return nil, err
	}

	found, hidden, err := scan.Tree(context.Background(), s.folders, model.Place{Root: model.RootLibrary, Rel: up})
	if err != nil {
		return nil, nil // a folder not all seen keeps its pictures
	}
	for _, f := range found {
		hidden = append(hidden, f.Name)
	}
	own := strings.TrimPrefix(move.Folder, up+"/") + "/"
	for _, name := range hidden {
		if scan.Music(name) && !strings.HasPrefix(name, own) {
			return nil, nil
		}
	}
	return names, nil
}

// Unfinished returns the move that waits to go on, none while one runs.
func (s *Service) Unfinished() (Unfinished, error) {
	var out Unfinished
	if s.many == nil || s.many.queue.Busy(askRun, "") {
		return out, nil
	}
	items, err := s.many.log.Moves()
	if err != nil {
		return out, err
	}
	for _, item := range items {
		// A crash may have come after the change and before the note, only for
		// the album the run was at: the first that waits.
		if item.State == model.MoveWaiting && out.Waiting == 0 {
			moved, err := s.many.log.MovedFrom(item.Run, item.Folder)
			if err != nil {
				return out, err
			}
			if moved {
				item.State = model.MoveDone
			}
		}
		switch item.State {
		case model.MoveWaiting:
			out.Waiting++
		case model.MoveDone:
			out.Done++
		case model.MoveSkipped:
			out.Skipped = append(out.Skipped, Skip{Folder: item.Folder, Why: SkipWhy(item.Why)})
		}
		out.Run = item.Run
	}
	if out.Waiting == 0 {
		return Unfinished{}, nil
	}
	return out, nil
}

// AskContinue queues what is left of the move.
func (s *Service) AskContinue() error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	left, err := s.Unfinished()
	if err != nil || left.Waiting == 0 {
		return err
	}
	items, err := s.many.log.Moves()
	if err != nil {
		return err
	}

	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	return s.startRun(Many{Purpose: ForMove, Run: left.Run}, s.moveTasks(items), nil)
}

// DropUnfinished forgets what is left of the move; what moved stays in the
// history.
func (s *Service) DropUnfinished() error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	left, err := s.Unfinished()
	if err != nil || left.Waiting == 0 {
		return err
	}
	return s.many.log.DropMoves(left.Run)
}
