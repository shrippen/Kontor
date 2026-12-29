package books

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
)

// A library has a folder in two lanes of the inbox, with a folder per book in each:
//
//	auto/Audiobooks/Fog     ◄─ AskLane ─►  preview/Audiobooks/Fog
//	sure ones go in alone                  nothing goes in alone

// askLane is the job that moves a book to the other lane.
const askLane jobs.Kind = "lane"

// ErrLane means a book can only go to the other of auto and preview.
var ErrLane = model.BadInput("no such lane for a book: auto or preview")

// bookLanes are the lanes of the inbox that hold books.
var bookLanes = []string{model.LaneAuto, model.LanePreview}

// laneOf is the lane a folder of the inbox lies in.
func laneOf(folder string) string {
	lane, _, _ := strings.Cut(folder, "/")
	return lane
}

// inboxIn is the folder of the library in a lane.
func (l Library) inboxIn(lane string) string { return path.Join(lane, path.Base(l.Inbox)) }

// InboxFolder is the folder of a library for new books in a lane, e.g.
// "preview/Audiobooks"; "" if there is no such library or lane.
func (s *Service) InboxFolder(library, lane string) string {
	found := s.shelves[library]
	if found == nil || !slices.Contains(bookLanes, lane) {
		return ""
	}
	return found.inboxIn(lane)
}

// isInbox says whether a folder is that of the library in a lane, and no book.
func (l Library) isInbox(folder string) bool {
	return slices.ContainsFunc(bookLanes, func(lane string) bool { return model.SameAnyCase(folder, l.inboxIn(lane)) })
}

// OtherLane is the lane the book can be moved to.
func (a Arrival) OtherLane() string {
	if a.Lane == model.LanePreview {
		return model.LaneAuto
	}
	return model.LanePreview
}

// movable makes sure the folder can be moved. One that cannot become a book can,
// unless not all of it is known.
func (a Arrival) movable() error {
	switch {
	case !a.Writes:
		return ErrReadOnly
	case slices.Contains([]model.BookProblem{model.BookLoose, model.BookName, model.BookUnread}, a.Problem):
		return ErrProblem
	case a.Building || a.Storing || a.Moving || a.Open != 0:
		return ErrNotNow
	}
	return nil
}

// ShowLane says where AskLane would move a book. It reads only the database.
func (s *Service) ShowLane(folder, lane string) (string, error) {
	found, err := s.Arrival(folder)
	if err == nil {
		err = found.movable()
	}
	if err != nil {
		return "", err
	}
	if lane != found.OtherLane() {
		return "", ErrLane
	}
	return path.Join(s.shelves[found.Library].inboxIn(lane), path.Base(folder)), nil
}

// AskLane queues the move of a book to the other lane, as a change of its library.
func (s *Service) AskLane(folder, lane string) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	to, err := s.ShowLane(folder, lane)
	if err != nil {
		return err
	}
	found, err := s.Arrival(folder)
	if err != nil {
		return err
	}
	kept := keptLane{To: []byte(to), Seen: Shown(FilesOf(found.WaitingBook))}
	return jobs.AddData(s.in.Queue, askLane, folder, kept, s.laneWork)
}

// toLane moves every file of a book, if they are those listed. What the owner
// entered stays with the book, also when the move is taken back.
func (s *Service) toLane(ctx context.Context, folder, to string) error {
	book, err := s.in.Waiting.Get(folder)
	if errors.Is(err, ErrNoBook) {
		return nil
	}
	if err != nil {
		return err
	}
	lib, err := s.shelf(book.Library)
	if err != nil {
		return err
	}
	if err := lib.Changes.InboxWritable(); err != nil {
		return err
	}
	b := build{s: s, lib: lib, book: book}
	if err := b.unchanged(ctx); err != nil {
		return err
	}
	if err := b.hash(ctx); err != nil {
		return err
	}
	planned, err := plan.Shelve(folder, b.held, model.Place{Root: model.RootInbox, Rel: to})
	if err != nil {
		return err
	}
	if planned, err = lib.Changes.Preview(planned, model.OriginOwner); err != nil {
		return err
	}
	return lib.Changes.Apply(planned.ID) // the book goes along (repos.Changes.End)
}
