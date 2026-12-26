package change

// ApplyIf is Apply for a change whose plan rests on more than the hashes of
// its files, such as the tags of a track: still looks at that under the lock,
// where no other change runs. nil asks nothing.
func (s *Service) ApplyIf(id int64, still func() error) error {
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
