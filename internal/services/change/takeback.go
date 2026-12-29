package change

import (
	"errors"
	"fmt"
	"slices"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// giveUp turns a change around. From here on it only goes back, also after
// a crash.
func (s *Service) giveUp(change model.Change, cause error) error {
	change.Note = cause.Error()
	if err := s.changes.SetState(change.ID, model.StateReverting, change.Note); err != nil {
		return errors.Join(cause, err)
	}
	return errors.Join(cause, s.takeBack(change))
}

// takeBack reverses every step that was done, also if one of them cannot
// be. What cannot be reversed stays, and the change is stuck until the owner
// asks for a retry. An error of the disk leaves the change as it is: the
// next repair tries again, as it does once its backup or inbox is there again.
func (s *Service) takeBack(change model.Change) error {
	var blocked, broken []error
	for seq := len(change.Steps) - 1; seq >= 0; seq-- {
		if err := s.sameDisks(change); err != nil {
			return err
		}
		err := s.reverse(change, seq)
		if errors.Is(err, ErrChanged) || errors.Is(err, apply.ErrExists) {
			blocked = append(blocked, err)
			continue
		}
		broken = append(broken, err)
	}
	if err := errors.Join(broken...); err != nil {
		return err
	}
	// Backup may have gone during the last step.
	if err := s.sameDisks(change); err != nil {
		return err
	}

	if len(blocked) == 0 {
		// The files are back, but what was there half-done may have been read.
		s.announce(change)
		if err := s.changes.SetState(change.ID, model.StateFailed, change.Note); err != nil {
			return err
		}
		s.unmarkBackup(change)
		return nil
	}
	why := errors.Join(blocked...)
	return errors.Join(why, s.changes.SetState(change.ID, model.StateStuck, why.Error()))
}

func (s *Service) reverse(change model.Change, seq int) error {
	step := change.Steps[seq]
	step.Depth = change.DepthOf(step)
	// The step, or an earlier try to reverse it, may have broken off.
	err := errors.Join(s.writer.Clean(step), s.writer.Clean(plan.ReverseStep(change, step)))
	if errors.Is(err, files.ErrOutside) {
		// A link out of the folders came meanwhile: the owner removes it.
		return fmt.Errorf("%w: %w", ErrChanged, err)
	}
	if err != nil {
		return err
	}
	status, err := s.writer.Status(step)
	if errors.Is(err, apply.ErrLink) {
		// A link is never moved: this step has done nothing.
		return nil
	}
	if err != nil {
		return err
	}

	// The file at To is the one an earlier step is to take away, and has
	// not yet: this step has done nothing.
	if status == apply.Foreign && emptiedBefore(change, seq) {
		return nil
	}
	switch status {
	case apply.Before, apply.Lost:
		return nil
	case apply.After:
		if step.ToSum == "" {
			if step.ToSum, err = s.writer.Sum(step.To); err != nil {
				return err
			}
		}
		return s.writer.Do(plan.ReverseStep(change, step))
	default:
		return fmt.Errorf("%w: %s is in the way", ErrChanged, step.To)
	}
}

// emptiedBefore says whether a step before seq moves the file away from
// where step seq puts its own.
func emptiedBefore(change model.Change, seq int) bool {
	return slices.ContainsFunc(change.Steps[:seq], func(step model.Step) bool {
		return step.Kind == model.StepMove && step.From == change.Steps[seq].To
	})
}
