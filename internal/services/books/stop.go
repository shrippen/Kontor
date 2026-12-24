package books

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"syscall"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
)

// What fails for one book often fails for all, as on a full disk. So a failure that is
// not surely the book's own stops all, and one book at a time tries whether it is over:
//
//	take ─► fails ─► all wait ─► the next in turn tries ─┬─ fails ─► all wait
//	                                                     └─ gets in ─► all go on

const (
	// roomLeft stays free on each disk, for covers, the database and other programs.
	roomLeft = 1 << 30
	// roomTimes is how many copies of a book lie on one disk for a while: the joined
	// sound beside the m4b made of it, that beside its copy in the library.
	roomTimes = 2
	// mostRate is the highest rate a book is encoded with, in bytes a second.
	mostRate = 128_000 / 8
)

var errNoRoom = errors.New("too little room")

// roomFor makes sure that all disks have room for a book before it is joined.
func (s *Service) roomFor(book model.WaitingBook) error {
	size := int64(book.Length.Seconds() * mostRate)
	var held int64
	for _, file := range book.Files {
		held += file.Size
	}
	need := roomTimes*max(size, held) + roomLeft

	folders := s.shelves[book.Library].Folders
	for _, root := range []model.Root{model.RootWork, model.RootLibrary, model.RootTrash} {
		free, err := s.in.free(folders, root)
		if err != nil {
			return fmt.Errorf("%w: how much is free for %s is not known: %w", errNoRoom, root, err)
		}
		if free < need {
			return fmt.Errorf("%w for %s: %d MB free, %d MB needed", errNoRoom, root, free>>20, need>>20)
		}
	}
	return nil
}

// diskFull says whether an error is about the room; ffmpeg only writes so.
func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || strings.Contains(strings.ToLower(err.Error()), syscall.ENOSPC.Error())
}

// stopOf is the last failure that stopped all books, or none. Did its book get other
// files, that is over, unless the disk was full.
func stopOf(waiting []model.WaitingBook) (out model.BookTry) {
	for _, book := range waiting {
		if failure := noted(book).Try; failure.Stop.After(out.Stop) && (failure.Stops > 0 || failsOf(book) > 0) {
			out = failure
		}
	}
	return out
}

// failed keeps with the book why it was not taken in, and when that is tried again:
//
//	it changed or is held by now         the next round, which says why
//	its folder is taken                  after a short pause
//	a fault of its own                   not with these files
//	library, program or room missing     all after a short pause: looking costs little
//	a full disk                          all after a pause that grows
//	all else, maybe the book's own       all after a short pause, it after one that grows
func (s *Service) failed(book model.WaitingBook, err error) (model.BookTry, error) {
	slog.Warn("import an audiobook", "folder", book.Folder, "err", err)
	if errors.Is(err, errHeld) || errors.Is(err, errMoving) || errors.Is(err, errChanged) || errors.Is(err, errEdited) || errors.Is(err, repos.ErrNoBook) {
		return model.BookTry{}, nil
	}
	now := s.in.now()
	failure := model.BookTry{End: model.HeldRetry, Flaw: err.Error(), Files: shown(filesOf(book)), Fails: 1 + failsOf(book)}
	soon := now.Add(pauseAfter(1))
	switch {
	case errors.Is(err, change.ErrTaken):
		failure.End, failure.Again = model.HeldPlace, soon
	case errors.Is(err, change.ErrImported):
		failure.End = model.HeldTwin
	case errors.Is(err, errDamaged):
		failure.End = model.HeldFailed
	case change.Unwritable(err), errors.Is(err, errNoRoom), errors.Is(err, errNoJoiner):
		failure.Again, failure.Stop = soon, soon
	case diskFull(err):
		failure.Stops = 1 + s.stopsSoFar()
		failure.Stop = now.Add(pauseAfter(failure.Stops))
		failure.Again = failure.Stop
	default:
		failure.Again, failure.Stop = now.Add(pauseAfter(failure.Fails)), soon
	}
	return failure, s.note(book.Folder, func(auto *model.BookAuto) { auto.Try = failure })
}

// stopsSoFar counts the full disks in a row, also of those that could not be stored.
func (s *Service) stopsSoFar() int {
	s.turn.Lock()
	out := s.in.auto.stop.Stops
	s.turn.Unlock()
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return out
	}
	return max(out, stopOf(waiting).Stops)
}

// failsOf is how often a book failed in a row with the files it has.
func failsOf(book model.WaitingBook) int {
	if last := noted(book).Try; last.Files == shown(filesOf(book)) {
		return last.Fails
	}
	return 0
}

// freed lets all books go on once one got in. One that waits for a fault that may be
// its own waits on.
func (s *Service) freed() error {
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return err
	}
	var errs []error
	for _, book := range waiting {
		if noted(book).Try.Stop.IsZero() {
			continue
		}
		errs = append(errs, s.note(book.Folder, func(auto *model.BookAuto) {
			if !auto.Try.Again.After(auto.Try.Stop) {
				auto.Try.Again = s.in.now()
			}
			auto.Try.Stop, auto.Try.Stops = time.Time{}, 0
		}))
	}
	return errors.Join(errs...)
}

// dropJoined removes what Kontor joined by itself for books other than the one in
// folder, so that one at most lies there. Previews of the owner stay.
func (s *Service) dropJoined(folder string) error {
	round, err := s.newRound(s.in.now())
	if err != nil {
		return err
	}
	for _, book := range round.waiting {
		if book.Work == "" || book.Folder == folder || s.shelves[book.Library] == nil {
			continue
		}
		if owned, err := round.owned(book); err != nil || owned {
			continue // in doubt it is his
		}
		if err := s.in.Waiting.SetPlan(book.Folder, "", 0); err != nil && !errors.Is(err, repos.ErrNoBook) {
			return err
		}
	}
	return s.tidyWork()
}
