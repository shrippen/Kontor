package change

import "kontor/internal/model"

// PlannedEdit returns the newest preview of an edit of a library folder,
// with its steps as Get gives them; the zero change when there is none, or
// the folder was changed since.
func (s *Service) PlannedEdit(folder string) (model.Change, error) {
	id, err := s.changes.PlannedEdit(folder)
	if err != nil || id == 0 {
		return model.Change{}, err
	}
	return s.changes.Get(id)
}
