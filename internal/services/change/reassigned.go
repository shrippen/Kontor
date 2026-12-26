package change

import (
	"slices"
	"strings"

	"kontor/internal/model"
)

// ErrReassigned means the owner assigned the files otherwise since the preview
// of an import (E-08).
var ErrReassigned = model.Unavailable("the files were assigned anew since the preview; ask for a new one")

// assigned refuses an import planned before the owner changed which file of
// its inbox folder is which track. Like Spares it holds for every way to carry
// out a change.
func (s *Service) assigned(change model.Change) error {
	if change.Kind != model.ChangeImport {
		return nil
	}
	pairings, err := s.changes.Pairings()
	if err != nil {
		return err
	}
	for folder, pairing := range pairings {
		from := func(step model.Step) bool {
			return step.From.Root == model.RootInbox && strings.HasPrefix(step.From.Rel, folder+"/")
		}
		if change.ID <= pairing.Void && slices.ContainsFunc(change.Steps, from) {
			return ErrReassigned
		}
	}
	return nil
}
