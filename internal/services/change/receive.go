package change

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// ErrUsed means an earlier album came in under this name: its history
// would be taken for that of the new one.
var ErrUsed = errors.New("an earlier album had this folder name")

// Put writes one file of a folder that comes in, e.g. "CD1/01.flac".
type Put func(rel string, data io.Reader) error

// Packed is a file that holds a folder, and is read as a whole.
type Packed interface {
	io.ReaderAt
	io.Seeker
}

// ReceivePacked is Receive for a folder that comes in one packed file, data:
// fill unpacks that, after it has come to its end.
func (s *Service) ReceivePacked(to model.Place, data io.Reader, fill func(Put, Packed) error) error {
	return s.receive(to, func(in *apply.Incoming) error {
		packed, err := in.Hold(data)
		if err != nil {
			return err
		}
		return errors.Join(fill(in.File, packed), packed.Close())
	})
}

// Receive takes a new folder into the inbox: fill puts its files, and only
// when it returns without an error does the folder show there, all at once.
// It is not a change with steps: nothing was there before to go back to.
func (s *Service) Receive(to model.Place, fill func(Put) error) error {
	return s.receive(to, func(in *apply.Incoming) error { return fill(in.File) })
}

func (s *Service) receive(to model.Place, fill func(*apply.Incoming) error) error {
	// Before the files come, so none is written for nothing, or onto the disk
	// below the empty mount point of the inbox.
	if err := s.knowInbox(); err != nil {
		return err
	}
	if err := s.unused(to); err != nil {
		return err
	}
	in, err := s.writer.Receive()
	if err != nil {
		return err
	}
	defer func() {
		if err := in.Drop(); err != nil {
			slog.Error("remove an unfinished upload", "err", err)
		}
	}()
	if err := fill(in); err != nil {
		return err
	}

	// Under the lock no change can take the place meanwhile.
	unlock, err := s.begin()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.unused(to); err != nil {
		return err
	}
	if err := in.Land(to); errors.Is(err, apply.ErrExists) {
		return fmt.Errorf("%w: %s", ErrOccupied, to)
	} else if err != nil {
		return err
	}
	return nil
}

// unused makes sure a new album in the inbox folder counts as new: nothing
// lies there, and no earlier import or undo holds the name (Tried).
func (s *Service) unused(to model.Place) error {
	there, err := scan.Exists(s.folders, to)
	if err != nil {
		return err
	}
	if there {
		return fmt.Errorf("%w: %s", ErrOccupied, to)
	}
	id, _, err := s.changes.Tried(to.Rel)
	if err != nil {
		return err
	}
	if id != 0 {
		return fmt.Errorf("%w: %s (change %d)", ErrUsed, to, id)
	}
	return nil
}
