package books

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// A sure book is taken in without the owner (G-06), as an album in auto is:
//
//	pass, scan ─► sift ─► held, why ─► label on the page
//	               │ only the length is missing      ▲
//	               ├─► askLength ─► Audible ─► sift ─┤
//	               └─► takeSure: preview, held? ─► change ─► sift
//
// Each of the two jobs is for one book and sifts again when it is over, so what
// the owner asks for gets its turn between two books.

// askLength is a job that asks Audible how long one book is.
const askLength jobs.Kind = "length"

const (
	// mostOff is how much the files of a sure book may be longer or shorter than
	// Audible says.
	mostOff = time.Minute
	// askPause is the wait after a question without an answer. It doubles each time
	// for the book, and holds once for all others.
	askPause = 10 * time.Minute
	// askLongest is the longest such wait.
	askLongest = 24 * time.Hour
)

// errLater is no fault of the book: a later round tries it again.
var errLater = errors.New("the book is taken in later")

// auto is what the rounds share.
type auto struct {
	taking, asking bool
	skipped        map[string]bool // those that ended with errLater in this round
}

// autoStart begins a round: it looks which waiting books are sure, and has them taken
// in one after the other. While read-only nothing is, and nobody is asked.
func (s *Service) autoStart() {
	if s.in == nil || !s.in.Queue.Serving() {
		return
	}
	s.turn.Lock()
	s.in.auto.skipped = map[string]bool{}
	s.turn.Unlock()
	s.sift()
}

// sift is sifted with its failure told: nobody waits for it.
func (s *Service) sift() {
	if err := s.sifted(time.Now()); err != nil {
		slog.Error("look for sure audiobooks", "err", err)
	}
}

// sifted notes with each waiting book why it is held, and queues the next to take in
// and the next to ask about.
func (s *Service) sifted(now time.Time) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	round, err := s.newRound()
	if err != nil {
		return err
	}

	take, ask := "", ""
	for _, book := range round.waiting {
		if s.shelves[book.Library] == nil || s.busy(book.Folder) {
			continue
		}
		held, err := round.held(book)
		if errors.Is(err, errLater) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.tell(book, held); err != nil {
			return err
		}
		switch {
		case held == "" && take == "" && !s.in.auto.skipped[book.Folder]:
			take = book.Folder
		case ask == "" && round.asks(book, held, now):
			ask = book.Folder
		}
	}
	return errors.Join(s.queueTake(take), s.queueAsk(ask))
}

// asks says whether Audible is to be asked about a book now, all else being right.
func (r round) asks(book model.WaitingBook, held model.BookHeld, now time.Time) bool {
	return (held == model.HeldAsk || held == model.HeldAway) && due(book, now) && !now.Before(r.askFrom)
}

// busy says whether a job of the owner is about the book.
func (s *Service) busy(folder string) bool {
	return s.in.Queue.Busy(askPreview, folder) || s.in.Queue.Busy(askStore, folder) || s.in.Asks.Busy(askAudible, folder)
}

// tell keeps why a book is held, for the page.
func (s *Service) tell(book model.WaitingBook, held model.BookHeld) error {
	if held == noted(book).Held {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Held = held })
}

func noted(book model.WaitingBook) model.BookAuto {
	if book.Auto == nil {
		return model.BookAuto{}
	}
	return *book.Auto
}

func (s *Service) note(folder string, change func(*model.BookAuto)) error {
	err := s.in.Waiting.Change(folder, func(book *model.WaitingBook) error {
		auto := noted(*book)
		change(&auto)
		book.Auto = &auto
		return nil
	})
	if errors.Is(err, repos.ErrNoBook) {
		return nil // it left the inbox meanwhile
	}
	return err
}

// end notes that a book is not taken in by itself as long as its files are these.
func (s *Service) end(book model.WaitingBook, why model.BookHeld, flaw string) error {
	return s.note(book.Folder, func(auto *model.BookAuto) {
		auto.Held, auto.End, auto.Flaw, auto.Files = why, why, flaw, shown(filesOf(book))
	})
}

// due says whether Audible may be asked about a book again.
func due(book model.WaitingBook, now time.Time) bool {
	auto := noted(book)
	if auto.Failures == 0 || !answersFor(book) {
		return true
	}
	wait := askPause
	for i := 1; i < auto.Failures && wait < askLongest; i++ {
		wait *= 2
	}
	return !now.Before(auto.Asked.Add(min(wait, askLongest)))
}

// answersFor says whether the last question was about the ASIN of the files.
func answersFor(book model.WaitingBook) bool {
	auto := noted(book)
	return auto.ASIN != "" && auto.ASIN == asinOf(book)
}

func (s *Service) queueTake(folder string) error {
	if folder == "" || s.in.auto.taking {
		return nil
	}
	// As an import of the owner: he can ask nothing of the book meanwhile.
	err := s.in.Queue.Add(jobs.Job{Kind: askStore, Key: folder, Run: func(ctx context.Context) error { return s.take(ctx, folder) }})
	s.in.auto.taking = err == nil
	return full(err)
}

func (s *Service) queueAsk(folder string) error {
	if folder == "" || s.in.auto.asking || s.in.Audnexus == nil || !s.in.Asks.Serving() {
		return nil
	}
	err := s.in.Asks.Add(jobs.Job{Kind: askLength, Key: folder, Run: func(ctx context.Context) error { return s.askLength(ctx, folder) }})
	s.in.auto.asking = err == nil
	return full(err)
}

// full lets a full queue pass: another round comes.
func full(err error) error {
	if errors.Is(err, jobs.ErrFull) {
		return nil
	}
	return err
}

// askLength asks Audible for the length of a book, by its ASIN alone.
func (s *Service) askLength(ctx context.Context, folder string) error {
	defer func() {
		s.turn.Lock()
		s.in.auto.asking = false
		s.turn.Unlock()
		if ctx.Err() == nil {
			s.sift()
		}
	}()
	book, err := s.in.Waiting.Get(folder)
	if errors.Is(err, repos.ErrNoBook) {
		return nil
	}
	if err != nil {
		return err
	}
	asin, shop := asinOf(book), s.shelves[book.Library].Shop
	if asin == "" {
		return nil // its files changed meanwhile
	}

	found, err := s.in.Audnexus.Book(ctx, asin, shop)
	if ctx.Err() != nil {
		return nil // no failure of Audible
	}
	if err == nil && !strings.EqualFold(found.ASIN, asin) {
		err = fmt.Errorf("%w: asked for %s, got %q", audnexus.ErrAnswer, asin, line(found.ASIN))
	}
	if errors.Is(err, audnexus.ErrUnknown) {
		found, err = model.Book{}, nil // that is an answer
	}
	if err != nil {
		slog.Warn("ask Audible for the length of a book; trying again later", "folder", folder, "err", err)
	}
	return s.note(folder, func(auto *model.BookAuto) {
		if auto.ASIN != asin || auto.Shop != shop {
			auto.Failures = 0
		}
		auto.ASIN, auto.Shop, auto.Asked, auto.Length = asin, shop, time.Now(), 0
		if err != nil {
			auto.Failures++
			return
		}
		auto.Failures, auto.Length = 0, max(found.Length, 0)
	})
}

// take takes one book in and goes on with the next.
func (s *Service) take(ctx context.Context, folder string) error {
	book, err := s.takeSure(ctx, folder)
	if ctx.Err() == nil {
		err = s.taken(book, err)
	}
	s.turn.Lock()
	s.in.auto.taking = false
	if err != nil {
		s.in.auto.skipped[folder] = true
	}
	s.turn.Unlock()
	if ctx.Err() == nil {
		s.sift()
	}
	return nil // the book says what went wrong
}

// taken keeps with the book why it was not taken in, and returns what a later round
// tries again.
func (s *Service) taken(book model.WaitingBook, err error) error {
	switch {
	case err == nil:
		slog.Info("audiobook import done", "folder", book.Folder)
		return nil
	case errors.Is(err, errLater), errors.Is(err, errChanged), errors.Is(err, errEdited), errors.Is(err, repos.ErrNoBook), change.Unwritable(err):
		slog.Warn("import an audiobook; trying again later", "folder", book.Folder, "err", err)
		return err
	}
	slog.Warn("import an audiobook", "folder", book.Folder, "err", err)
	why := model.HeldFailed
	if errors.As(err, new(*change.TakenError)) {
		why = model.HeldPlace
	}
	return s.end(book, why, err.Error())
}

// takeSure makes the preview of a book and takes it in, if it is still sure then:
// joining its files takes long.
func (s *Service) takeSure(ctx context.Context, folder string) (model.WaitingBook, error) {
	book, err := s.stillSure(folder)
	if err != nil {
		return book, err
	}
	now := s.shelves[book.Library].unit(ctx, folder)
	if now.err != nil || !now.quiet(time.Now().Add(-s.in.Quiet)) {
		return book, errLater
	}
	if err := s.preview(ctx, folder, model.OriginAuto); err != nil {
		return book, err
	}
	if _, err := s.stillSure(folder); err != nil {
		return book, err
	}
	planned, err := s.arrival(folder)
	if err != nil {
		return book, err
	}
	if planned.Change == nil {
		return book, errLater
	}
	return book, s.takeIn(planned, planned.Change.ID)
}

// stillSure returns the book of a folder, or errLater if anything holds it now.
func (s *Service) stillSure(folder string) (model.WaitingBook, error) {
	round, err := s.newRound()
	if err != nil {
		return model.WaitingBook{Folder: folder}, err
	}
	for _, book := range round.waiting {
		if book.Folder != folder {
			continue
		}
		held, err := round.held(book)
		if err == nil && held != "" {
			err = errLater
		}
		return book, err
	}
	return model.WaitingBook{Folder: folder}, errLater
}
