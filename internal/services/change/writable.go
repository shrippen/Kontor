package change

import (
	"errors"

	"kontor/internal/files/apply"
)

// Whether a library can be written is asked of its disk, which may take long. The
// answer is kept here for the pages, which never wait for one.
//
//	Writable, TryWritable, every change ─► keep ─► Known ─► pages

// Writability is what the library answered the last time.
type Writability struct {
	Asked bool  // false: not since the start of Kontor
	Err   error // why it cannot be written; nil: it can
}

// Known is the kept answer. It touches no disk.
func (s *Service) Known() Writability {
	if last := s.known.Load(); last != nil {
		return *last
	}
	return Writability{}
}

// Refuse keeps why work failed that is about the library as a whole, see Unwritable.
func (s *Service) Refuse(err error) { s.known.Store(&Writability{Asked: true, Err: err}) }

// keep keeps what the library answered. Another writer says nothing of it, nor
// does the read-only switch.
func (s *Service) keep(err error) {
	switch {
	case errors.Is(err, ErrBusy), errors.Is(err, apply.ErrReadOnly):
	case err != nil:
		s.Refuse(err)
	default:
		s.known.Store(&Writability{Asked: true})
	}
}

// Writable says whether a change may run now: the library is the known
// one and no other writer holds it long.
func (s *Service) Writable() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	unlock()
	return nil
}

// TryWritable is Writable that waits for no other writer: ErrBusy while one
// holds the lock. For what only a page asks.
func (s *Service) TryWritable() (err error) {
	defer func() { s.keep(err) }()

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
