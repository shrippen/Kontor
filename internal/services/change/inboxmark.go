package change

import (
	"crypto/rand"
	"errors"
	"slices"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The mark tells the inbox from an empty mount point, as that of the library.
// The inbox is that of all libraries; the service of the music keeps its mark.
//
//	stored   folder          upload, undo of an import
//	none     none            lays a new one (the upload)
//	none     x               takes x over
//	x        x               goes on
//	x        none or y       refused until "kontor adopt"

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

// fillsInbox says whether a change brings files into the inbox.
func fillsInbox(change model.Change) bool {
	return slices.ContainsFunc(change.Steps, func(s model.Step) bool { return s.To.Root == model.RootInbox })
}

// MarkInbox gives an inbox its first mark once it has a file in it: an empty
// one may be a mount point. While read-only nothing is written.
func (s *Service) MarkInbox() error {
	known, err := s.marks.Inbox().Get()
	if err != nil || known != "" {
		return err
	}
	filled, err := scan.Taken(s.folders, model.Place{Root: model.RootInbox, Rel: "."})
	if err != nil || !filled {
		return err
	}
	if err := s.knowInbox(); !errors.Is(err, apply.ErrReadOnly) {
		return err
	}
	return nil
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
	return s.keepInbox("")
}

// adoptInbox takes what the owner says is the inbox: the mark it has, else the
// known one, which got lost, else a new one. An inbox that is not there and was
// never marked has nothing to confirm.
func (s *Service) adoptInbox() error {
	s.marking.Lock()
	defer s.marking.Unlock()

	known, err := s.marks.Inbox().Get()
	if err != nil {
		return err
	}
	if err := s.keepInbox(known); known != "" || !errors.Is(err, apply.ErrFolder) {
		return err
	}
	return nil
}

// keepInbox stores the mark of the inbox. One without gets mark, "" for a new
// one.
func (s *Service) keepInbox(mark string) error {
	found, err := s.writer.InboxMark()
	if err != nil {
		return err
	}
	if found == "" {
		if found = mark; found == "" {
			found = rand.Text()
		}
		if err := s.writer.SetInboxMark(found); err != nil {
			return err
		}
	}
	return s.marks.Inbox().Set(found)
}
