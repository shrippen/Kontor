package change

import "kontor/internal/files/apply"

// ErrBusy means another writer holds the lock: nothing is known of the library.
var ErrBusy = apply.ErrBusy

// locks makes the writer the only one, waiting for its turn or not.
type locks interface {
	Lock() (unlock func(), err error)
	TryLock() (unlock func(), err error)
}

// TryWritable is Writable that waits for no other writer: ErrBusy while one
// holds the lock. For what only a page asks.
func (s *Service) TryWritable() error {
	if err := s.needed(); err != nil {
		return err
	}
	unlock, err := s.writer.TryLock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.identify(); err != nil {
		return s.named(err)
	}
	return nil
}
