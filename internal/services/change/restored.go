package change

import (
	"errors"
	"fmt"
	"path"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
)

// Resting says whether nothing may be taken in without the owner: the database
// is an older copy, which does not know what he took back since (A-04).
func (s *Service) Resting() (bool, error) { return s.changes.Resting() }

// EndRest lets albums and books be taken in by themselves again.
func (s *Service) EndRest() error { return s.changes.EndRest() }

// settleRestored ends the changes that were at work when the copy was made that
// is in use again. The log stops there, so the files alone tell. None is
// touched but what a step left half written. Steps go one after the other, also
// back, so all before the last one done were done too:
//
//	no step done                   ─► failed: it went back, or never began
//	a step after the last one waits ─► stuck, for the owner
//	else                           ─► applied, though files changed since
func (s *Service) settleRestored() error {
	ids, err := s.changes.Restored()
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		change, err := s.changes.Full(id)
		if err != nil {
			return err
		}
		// It ended at some time since the copy, not now.
		errs = append(errs, s.settle(change), s.changes.ForgetEnd(id))
	}
	return errors.Join(errs...)
}

// judgeable makes sure the files of a restored change can tell how it ended: on
// an empty mount point all seems to be gone. The mark of the open change says
// nothing here: it goes when that ends.
func (s *Service) judgeable(change model.Change) error {
	if change.Retires() {
		if err := s.knownBackup(); err != nil {
			return fmt.Errorf("change %d: %w", change.ID, err)
		}
	}
	return s.sameInbox(change)
}

func (s *Service) settle(change model.Change) error {
	if err := s.judgeable(change); err != nil {
		return err
	}
	if err := s.clean(change); err != nil {
		return err
	}

	var done, waiting []int // waiting ones after the last done
	for seq := range change.Steps {
		status, err := s.standing(change, seq)
		if err != nil {
			return err
		}
		switch status {
		case apply.Before:
			waiting = append(waiting, seq)
		case apply.After:
			done, waiting = append(done, seq), nil
		}
	}
	if len(done) == 0 {
		return s.changes.SetState(change.ID, model.StateFailed, change.Note)
	}
	for _, seq := range waiting {
		if left, err := s.leftSince(change, seq, done[len(done)-1]); err != nil || !left {
			return err
		}
	}

	for _, seq := range done {
		sum, err := s.writer.Sum(change.Steps[seq].To)
		if err != nil {
			return err
		}
		change.Steps[seq].ToSum = sum
		if err := s.changes.MarkDone(change.ID, seq, sum); err != nil {
			return err
		}
	}
	return s.ended(change)
}

// leftSince says whether the file of a step that seems to wait was there and
// left with its folder, so that the step is done:
//
//	edit, folder moved then:  move 1, copy 1 (gone), move 2, copy 2 (gone, last)
//
// A new text or picture goes into a folder that is there. A copy in place of the
// only file cannot be told from one that never came, as its folder went with that.
func (s *Service) leftSince(change model.Change, seq, last int) (bool, error) {
	step := change.Steps[seq]
	if step.Kind == model.StepWrite {
		folder := model.Place{Root: step.To.Root, Rel: path.Dir(step.To.Rel)}
		there, err := s.exists(folder)
		return !there, err
	}

	// What the steps before put into that folder.
	put := 0
	for _, before := range change.Steps[:last+1] {
		if before.To.Root != step.To.Root || path.Dir(before.To.Rel) != path.Dir(step.To.Rel) {
			continue
		}
		there, err := s.exists(before.To)
		if err != nil || there {
			return false, err
		}
		put++
	}
	return put > 0, nil
}

func (s *Service) exists(place model.Place) (bool, error) {
	full, err := s.folders.Abs(place)
	if err != nil {
		return false, err
	}
	return files.Exists(full)
}

// standing is where a step stands, where the log no longer helps Status:
//
//	move old ─► trash, new file in old's place: done, if trash has that very file
//	copy inbox ─► library, then inbox ─► trash: compared with what is in the trash
//	old still in the place of new: not done, though the same recording looks alike
func (s *Service) standing(change model.Change, seq int) (apply.Status, error) {
	step := change.Steps[seq]
	if held, err := s.oldThere(change, seq); err != nil || held {
		return apply.Before, err
	}
	step.Depth = change.DepthOf(step)
	status, err := s.writer.Status(step)
	if errors.Is(err, apply.ErrLink) {
		return apply.Before, nil // a link is never moved
	}
	if err != nil || status != apply.Foreign || emptiedBefore(change, seq) && step.Kind == model.StepMove {
		return status, err
	}

	if step.Kind == model.StepCopy {
		for _, later := range change.Steps[seq+1:] {
			if later.Kind == model.StepMove && later.From == step.From {
				step.From = later.To
				return s.writer.Status(step)
			}
		}
		return status, nil
	}
	if step.Kind != model.StepMove {
		return status, nil
	}
	sum, err := s.writer.Sum(step.To)
	if err == nil && sum == step.FromSum {
		return apply.After, nil
	}
	return status, err
}

// oldThere says whether the file that has to go before this step still lies in
// its place.
func (s *Service) oldThere(change model.Change, seq int) (bool, error) {
	for _, before := range change.Steps[:seq] {
		if before.Kind != model.StepMove || before.From != change.Steps[seq].To {
			continue
		}
		before.Depth = change.DepthOf(before)
		status, err := s.writer.Status(before)
		if errors.Is(err, apply.ErrLink) {
			return true, nil
		}
		return status == apply.Before, err
	}
	return false, nil
}
