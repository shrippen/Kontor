package change

import (
	"cmp"
	"slices"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// ErrKept means a change would write a field that is protected by now.
var ErrKept = model.Unavailable("a field was protected since the preview; ask for a new one")

// Spares refuses a proposal of MusicBrainz that would write a field the owner
// protected after its preview (T-03). Every way to carry out a change comes
// through here: a page, the command line, a preview that waited. What the owner
// wishes himself may write any field.
func (s *Service) Spares(change model.Change) error {
	if !change.Proposed {
		return nil
	}
	kept, err := s.changes.Kept(cmp.Or(change.Replaces, change.Folder))
	if err != nil {
		return err
	}
	for _, tag := range kept {
		same := func(other string) bool { return plan.SameKept(tag, other) }
		// An import brings whole files: any field may be in them.
		if !slices.ContainsFunc(change.Spared, same) && (change.Kind == model.ChangeImport || writes(change, same)) {
			return ErrKept
		}
	}
	return nil
}

// writes says whether a step sets or removes a tag the test picks.
func writes(change model.Change, picks func(string) bool) bool {
	for _, step := range change.Steps {
		for name := range step.After {
			if picks(name) {
				return true
			}
		}
	}
	return false
}
