package change

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The mark tells the inbox from an empty mount point, as that of the library.
// The inbox is that of all libraries, so each service asks the same stored mark;
// that of the music lays it.
//
//	stored   folder      a folder comes in   a change uses the inbox   adopt
//	none     none        lays a new one      goes on                   lays a new one
//	none     x           takes x over        goes on                   takes x over
//	x        x           goes on             goes on                   keeps x
//	x        none        refused             stays as it is            lays a new one, never x
//	x        y           refused             stays as it is            takes y over

// ErrInbox means the folder is not the inbox Kontor knows, e.g. the empty
// mount point of a disk that is not there.
var ErrInbox = errors.New("this is not the inbox Kontor knows: is it mounted? If its file .kontor-inbox is gone, run kontor adopt (with read_only: false, as it writes that file)")

// PresentInbox makes sure the inbox is there. It changes nothing.
func (s *Service) PresentInbox() error {
	found, err := s.writer.InboxMark()
	if err != nil {
		return err
	}
	is, err := s.marks.Inbox().Check(found)
	if err != nil {
		return err
	}
	if is == repos.LibraryOther {
		return ErrInbox
	}
	return nil
}

// usesInbox says whether a change takes files from the inbox or brings some
// there. Without its disk the files would seem lost, and those in the trash
// would go back into the mount point.
func usesInbox(change model.Change) bool {
	return slices.ContainsFunc(change.Steps, func(s model.Step) bool {
		return s.From.Root == model.RootInbox || s.To.Root == model.RootInbox
	})
}

// sameInbox makes sure the inbox of a change is there; else nothing is touched.
func (s *Service) sameInbox(change model.Change) error {
	if !usesInbox(change) {
		return nil
	}
	if err := s.PresentInbox(); err != nil {
		return fmt.Errorf("change %d: %w", change.ID, err)
	}
	return nil
}

// sameDisks is sameBackup and sameInbox, asked before an open change goes on.
func (s *Service) sameDisks(change model.Change) error {
	if err := s.sameBackup(change); err != nil {
		return err
	}
	return s.sameInbox(change)
}

// MarkInbox gives an inbox its first mark once one of its lanes has a file: an
// empty one may be a mount point. What else lies there, perhaps shut, does not
// count. While read-only nothing is written.
func (s *Service) MarkInbox(lanes ...string) error {
	known, err := s.marks.Inbox().Get()
	if err != nil || known != "" {
		return err
	}
	var errs []error
	for _, lane := range lanes {
		filled, err := scan.Taken(s.folders, model.Place{Root: model.RootInbox, Rel: lane})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !filled {
			continue
		}
		if err := s.knowInbox(); !errors.Is(err, apply.ErrReadOnly) {
			return err
		}
		return nil
	}
	return errors.Join(errs...)
}

// knowInbox is PresentInbox before a write: the first one marks the inbox.
func (s *Service) knowInbox() error {
	s.marking.Lock()
	defer s.marking.Unlock()

	if err := s.PresentInbox(); err != nil {
		return err
	}
	marks := s.marks.Inbox()
	if known, err := marks.Get(); err != nil || known != "" {
		return err
	}
	return s.keepInbox()
}

// InboxAdoption is what adopt did with the inbox.
type InboxAdoption int

const (
	InboxKept   InboxAdoption = iota // it has the known mark
	InboxMarked                      // it had none and got a new one
	InboxTaken                       // its mark is the known one now
	InboxAbsent                      // there is no such folder, and none was known
)

// waitingForInbox are the changes of all libraries that are not over and need
// the inbox: the next repair goes on with them in the folder that is adopted.
func (l Libraries) waitingForInbox() ([]int64, error) {
	var out []int64
	for _, s := range l {
		open, err := s.changes.Open()
		if err != nil {
			return nil, err
		}
		for _, id := range open {
			change, err := s.changes.Get(id)
			if err != nil {
				return nil, err
			}
			if usesInbox(change) {
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// adoptInbox takes what the owner says is the inbox: the mark it has, else a
// new one. The known one is never written again: the empty mount point would
// carry it, and pass for the disk from then on.
func (s *Service) adoptInbox() (InboxAdoption, error) {
	s.marking.Lock()
	defer s.marking.Unlock()

	known, err := s.marks.Inbox().Get()
	if err != nil {
		return InboxKept, err
	}
	found, err := s.writer.InboxMark()
	if err != nil {
		return InboxKept, err
	}
	did := InboxTaken
	switch found {
	case "":
		did = InboxMarked
	case known:
		return InboxKept, nil
	}
	err = s.keepInbox()
	if known == "" && errors.Is(err, apply.ErrFolder) {
		return InboxAbsent, nil
	}
	return did, err
}

// keepInbox stores the mark of the inbox; one without gets a new one.
func (s *Service) keepInbox() error {
	found, err := s.writer.InboxMark()
	if err != nil {
		return err
	}
	if found == "" {
		found = rand.Text()
		if err := s.writer.SetInboxMark(found); err != nil {
			return err
		}
	}
	return s.marks.Inbox().Set(found)
}
