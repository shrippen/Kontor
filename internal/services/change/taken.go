package change

// Taken counts for many folders the changes that took files out of them.
func (s *Service) Taken(folders []string) (map[string]int, error) {
	return s.changes.Taken(folders)
}
