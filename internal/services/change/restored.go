package change

import (
	"errors"

	"kontor/internal/files/apply"
	"kontor/internal/model"
)

// Resting says whether nothing may be taken in without the owner: the database
// is an older copy, which does not know what he took back since (A-04).
func (s *Service) Resting() (bool, error) { return s.changes.Resting() }

// EndRest lets albums and books be taken in by themselves again.
func (s *Service) EndRest() error { return s.changes.EndRest() }

// settleRestored ends the changes that were at work when the copy was made that
// is in use again. The log stops there, so the files alone tell, and none is
// touched:
//
//	something done, nothing left to do ─► applied, though files changed since
//	nothing done                       ─► failed: it went back, or never began
//	both                               ─► stuck, for the owner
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
		errs = append(errs, s.settle(change))
	}
	return errors.Join(errs...)
}

func (s *Service) settle(change model.Change) error {
	var done []int
	waits := false
	for seq := range change.Steps {
		status, err := s.standing(change, seq)
		if err != nil {
			return err
		}
		waits = waits || status == apply.Before
		if status == apply.After {
			done = append(done, seq)
		}
	}
	if len(done) == 0 {
		return s.changes.SetState(change.ID, model.StateFailed, change.Note)
	}
	if waits {
		return nil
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

// standing is where a step stands, where the log no longer helps Status:
//
//	move old ─► trash, new file in old's place: done, if trash has that very file
//	copy inbox ─► library, then inbox ─► trash: compared with what is in the trash
func (s *Service) standing(change model.Change, seq int) (apply.Status, error) {
	step := change.Steps[seq]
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
