package change

import (
	"errors"
	"io/fs"

	"kontor/internal/files/apply"
)

// ErrBusy means another writer holds the lock: nothing is known of the library.
var ErrBusy = apply.ErrBusy

// locks makes the writer the only one, waiting for its turn or not, or says whether one is
// at work.
type locks interface {
	Lock() (unlock func(), err error)
	TryLock() (unlock func(), err error)
	Idle() error
}

// NoteCut, asked of the music, notes with each change that is running, of any library, that it was interrupted,
// if no writer is at work: only who holds the lock carries one out, in this process or
// another. The repair takes the note back before it goes on. So a page can tell from the
// database alone. While a writer is at work nothing is noted, nor while a scan holds the lock.
func (s *Service) NoteCut() error {
	running, err := s.changes.Uncut()
	if err != nil || !running {
		return err
	}
	err = s.idle() // a disk that does not answer must not hold up the database
	if err == nil {
		err = s.changes.NoteCut(s.idle)
	}
	if errors.Is(err, ErrBusy) {
		return nil
	}
	return err
}

// idle is the Idle of the writer; in doubt a writer is at work. If the file of the lock is
// missing the mark tells: each writer needs that of the music, so without it the disk is
// away and nobody writes.
func (s *Service) idle() error {
	err := s.writer.Idle()
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mark, err := s.writer.Mark()
	if err == nil && mark != "" {
		return ErrBusy
	}
	return err
}

// resumed returns the changes to repair, which are no longer told as interrupted: the
// caller, who holds the lock, is at them.
func (s *Service) resumed() ([]int64, error) {
	ids, err := s.changes.Unfinished()
	if err != nil || len(ids) == 0 {
		return ids, err
	}
	return ids, s.changes.Resume()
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
