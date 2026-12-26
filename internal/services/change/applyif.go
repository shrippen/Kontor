package change

import "errors"

// ApplyIf is Apply for a change whose plan rests on more than the hashes of
// its files, such as the tags of a track: still looks at that under the lock,
// where no other change runs. nil asks nothing.
//
// A change with still that did not begin is dropped: Apply of its number would
// not ask still again.
func (s *Service) ApplyIf(id int64, still func() error) (err error) {
	if still != nil {
		defer func() {
			if err != nil {
				err = errors.Join(err, s.changes.Drop(id))
			}
		}()
	}

	unlock, err := s.begin()
	if err != nil {
		return err
	}
	defer unlock()

	if still != nil {
		if err := still(); err != nil {
			return err
		}
	}
	return s.applyLocked(id)
}
