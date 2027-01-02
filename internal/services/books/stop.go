package books

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"syscall"
	"time"

	"kontor/internal/files"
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
	// mostRate is the highest rate a book is encoded with, in bytes a second.
	mostRate = 128_000 / 8
	// mostFrays is how often in a row a book with a file that lacks its last moment
	// may fail to join before that counts as damage.
	mostFrays = 3
)

var errNoRoom = errors.New("too little room")

// roomFor makes sure that all disks have room for a book before it is joined.
func (s *Service) roomFor(book model.WaitingBook) error {
	rooms := map[model.Root]files.Room{}
	for _, root := range []model.Root{model.RootInbox, model.RootWork, model.RootLibrary, model.RootTrash} {
		var err error
		if rooms[root], err = s.in.room(s.shelves[book.Library].Folders, root); err != nil {
			return fmt.Errorf("%w: how much is free for %s is not known: %w", errNoRoom, root, err)
		}
	}
	need := needs(book, rooms)
	for _, root := range []model.Root{model.RootWork, model.RootLibrary, model.RootTrash} {
		if room := rooms[root]; need[room.Disk] > 0 && room.Free < need[room.Disk]+roomLeft {
			return fmt.Errorf("%w for %s: %d MB free, %d MB needed", errNoRoom, root, room.Free>>20, (need[room.Disk]+roomLeft)>>20)
		}
	}
	return nil
}

// needs is what a book takes for a while on each disk, the most of two moments:
//
//	joining    work: the joined sound, and the m4b made of it
//	taking in  work: the m4b; library: its copy; trash: the files, if they cross to its disk
func needs(book model.WaitingBook, rooms map[model.Root]files.Room) map[uint64]int64 {
	var held int64
	for _, file := range book.Files {
		held += file.Size
	}
	size := max(held, int64(book.Length.Seconds()*mostRate))
	joining, taking := map[uint64]int64{}, map[uint64]int64{}
	if joins(book) {
		joining[rooms[model.RootWork].Disk] = 2 * size
		taking[rooms[model.RootWork].Disk] = size
	}
	taking[rooms[model.RootLibrary].Disk] += size
	if trash := rooms[model.RootTrash].Disk; trash != rooms[model.RootInbox].Disk {
		taking[trash] += held
	}
	for disk, size := range joining {
		taking[disk] = max(taking[disk], size)
	}
	return taking
}

// DiskFull says whether an error is about the room; ffmpeg only writes so.
func DiskFull(err error) bool {
	said := strings.ToLower(err.Error())
	return slices.ContainsFunc([]syscall.Errno{syscall.ENOSPC, syscall.EDQUOT}, func(full syscall.Errno) bool {
		return errors.Is(err, full) || strings.Contains(said, full.Error())
	})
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
//	the inbox is not the known one       the next round: it is none of the book
//	its folder is taken                  after a short pause
//	a fault of its own                   not with these files
//	a frayed file does not join          as all else, the third time as damage
//	inbox, library, program, room gone   all after a short pause: looking costs little
//	a full disk                          all after a pause that grows
//	all else, maybe the book's own       all after a short pause, it after one that grows
func (s *Service) failed(book model.WaitingBook, err error) (model.BookTry, error) {
	slog.Warn("import an audiobook", "folder", book.Folder, "err", err)
	if errors.Is(err, errHeld) || errors.Is(err, errMoving) || errors.Is(err, ErrChanged) || errors.Is(err, errEdited) || errors.Is(err, repos.ErrNoBook) || errors.Is(err, change.ErrInbox) {
		return model.BookTry{}, s.note(book.Folder, func(auto *model.BookAuto) { auto.Try = noted(book).Try }) // it was none
	}
	frays := 0
	if errors.Is(err, errFrayed) {
		frays = 1 + fraysOf(book)
	}
	if frays >= mostFrays {
		err = fmt.Errorf("%w: %w", errDamaged, err)
	}

	now := s.in.now()
	failure := model.BookTry{End: model.HeldRetry, Flaw: err.Error(), Files: Shown(FilesOf(book)), Fails: 1 + failsOf(book), Frays: frays}
	soon := now.Add(pauseAfter(1))
	switch {
	case errors.Is(err, change.ErrTaken):
		failure.End, failure.Again = model.HeldPlace, soon
	case errors.Is(err, change.ErrImported):
		failure.End = model.HeldTwin
	case errors.Is(err, errDamaged):
		failure.End = model.HeldFailed
	case change.Unwritable(err), errors.Is(err, errNoRoom), errors.Is(err, errNoJoiner), errors.Is(err, errInbox):
		failure.Again, failure.Stop = soon, soon
	case DiskFull(err):
		failure.Stops = 1 + s.stopsSoFar(book)
		failure.Stop = now.Add(pauseAfter(failure.Stops))
		failure.Again = failure.Stop
	default:
		failure.Again, failure.Stop = now.Add(pauseAfter(failure.Fails)), soon
	}
	return failure, s.note(book.Folder, func(auto *model.BookAuto) { auto.Try = failure })
}

// trying notes a try as failed before it begins: if what becomes of it cannot be kept, it
// is still known as one of Kontor, not of the owner. It holds nothing, but keeps the
// count of full disks, which is nowhere else if no other book waits, and why it failed
// before, for the pages.
func (s *Service) trying(book model.WaitingBook) error {
	failure := model.BookTry{End: model.HeldRetry, Files: Shown(FilesOf(book)), Fails: 1 + failsOf(book), Frays: fraysOf(book), Again: s.in.now(), Stops: noted(book).Try.Stops}
	if last := noted(book).Try; last.End == model.HeldRetry && failsOf(book) > 0 {
		failure.Flaw = last.Flaw
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Try = failure })
}

// stopsSoFar counts the full disks in a row, also of those that could not be
// stored, and those of the book tried now, as it was before.
func (s *Service) stopsSoFar(book model.WaitingBook) int {
	s.turn.Lock()
	out := max(s.in.auto.stop.Stops, noted(book).Try.Stops)
	s.turn.Unlock()
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return out
	}
	return max(out, stopOf(waiting).Stops)
}

// failsOf is how often a book failed in a row with the files it has.
func failsOf(book model.WaitingBook) int {
	if last := noted(book).Try; last.Files == Shown(FilesOf(book)) {
		return last.Fails
	}
	return 0
}

// fraysOf is failsOf for a frayed file that did not join.
func fraysOf(book model.WaitingBook) int {
	if failsOf(book) == 0 {
		return 0
	}
	return noted(book).Try.Frays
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
		if last := noted(book).Try; last.Stop.IsZero() && last.Stops == 0 {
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
	away, err := s.in.Waiting.Away()
	if err != nil {
		return err
	}
	for _, book := range slices.Concat(round.waiting, away) {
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
