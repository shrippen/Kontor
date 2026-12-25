package change

import "kontor/internal/model"

// Previews returns TriedStates and what counts of each folder's preview at once,
// for who counts many folders.
func (s *Service) Previews(folders []string) (map[string]model.ChangeState, map[string]model.Preview, error) {
	return s.changes.Previews(folders)
}
