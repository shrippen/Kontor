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

	inbox bool // Err is about the inbox: the library alone does not lift it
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
// does the read-only switch. That it can be written says nothing of an inbox
// that is away: only who asked the inbox may forget that (allow).
func (s *Service) keep(err error) {
	switch {
	case errors.Is(err, ErrBusy), errors.Is(err, apply.ErrReadOnly):
	case err != nil:
		s.Refuse(err)
	case !s.Known().inbox:
		s.allow()
	}
}

// allow keeps that nothing stands in the way.
func (s *Service) allow() { s.known.Store(&Writability{Asked: true}) }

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

// InboxWritable is Writable for what takes from the inbox or writes there: its
// disk has to be there too. Asked before the work, no album is blamed for it,
// and no preview is left behind.
func (s *Service) InboxWritable() error {
	if err := s.Writable(); err != nil {
		return err
	}
	return s.askInbox()
}

// askInbox asks the inbox and keeps its answer; the library has answered.
func (s *Service) askInbox() error {
	if err := s.PresentInbox(); err != nil {
		s.known.Store(&Writability{Asked: true, Err: err, inbox: true})
		return err
	}
	s.allow()
	return nil
}

// TryWritable is Writable that waits for no other writer: ErrBusy while one
// holds the lock. For what only the pages of the inbox ask, so the inbox has to
// be there as well.
func (s *Service) TryWritable() error {
	if err := s.tryLibrary(); err != nil {
		s.keep(err)
		return err
	}
	return s.askInbox()
}

// tryLibrary is the part of TryWritable about the library.
func (s *Service) tryLibrary() error {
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
