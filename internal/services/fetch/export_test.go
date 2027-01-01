package fetch

import "kontor/internal/services/background"

// Unserved lets a stopped service work once more, with nobody taking up what
// would wake Serve, so that a test sees it.
func (s *Service) Unserved() {
	s.beside = background.Group{}
	select {
	case <-s.wake:
	default:
	}
}

// Woken says whether Serve was asked to look for work, once all work ended.
func (s *Service) Woken() bool {
	s.beside.End()
	return len(s.wake) > 0
}
