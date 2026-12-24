package books

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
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
	// askPause is the wait after a question without an answer, and after a book that
	// could not be taken in. It doubles each time for the book; after a question it
	// holds once for all others.
	askPause = 10 * time.Minute
	// askLongest is the longest such wait.
	askLongest = 24 * time.Hour
)

var (
	// errHeld means something holds the book by now: the next look says what.
	errHeld = errors.New("the book is not sure any more")
	// errMoving means somebody writes to the files; the next pass knows more.
	errMoving = errors.New("the files of the book still change")
)

// auto is what the rounds share. No way out of a job may lead to the same one at once,
// also when nothing can be stored: askFrom and rest hold without the database.
type auto struct {
	taking, asking bool
	askFrom        time.Time       // Audible is left alone until then
	rest           map[string]rest // by folder
}

// rest is a book that is not tried before until; zero: not in this round.
type rest struct {
	until time.Time
	held  model.BookHeld // what to say meanwhile, if nothing else holds it
}

// autoStart begins a round: it looks which waiting books are sure, and has them taken
// in one after the other. While read-only nothing is, and nobody is asked.
func (s *Service) autoStart() {
	if s.in == nil || !s.in.Queue.Serving() {
		return
	}
	now := time.Now()
	s.turn.Lock()
	maps.DeleteFunc(s.in.auto.rest, func(_ string, one rest) bool { return !now.Before(one.until) })
	s.turn.Unlock()
	s.sift("")
}

// sift is sifted with its failure told: nobody waits for it.
func (s *Service) sift(over string) {
	if err := s.sifted(time.Now(), over); err != nil {
		slog.Error("look for sure audiobooks", "err", err)
	}
}

// sifted notes with each waiting book why it is held, and queues the next to take in
// and the next to ask about. over is the book whose job calls this as its last act: it
// still counts as busy.
func (s *Service) sifted(now time.Time, over string) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	round, err := s.newRound(now)
	if err != nil {
		return err
	}

	take, ask := "", ""
	for _, book := range round.waiting {
		if s.shelves[book.Library] == nil || book.Folder != over && s.busy(book.Folder) {
			continue
		}
		held, flaw, err := round.held(book)
		if err != nil {
			return err
		}
		resting, rests := s.in.auto.rest[book.Folder]
		switch {
		case held == "" && rests:
			held = resting.held
		case held == "":
			held, take = model.HeldNext, cmp.Or(take, book.Folder)
		case ask == "" && round.asks(book, held) && !now.Before(s.in.auto.askFrom):
			ask = book.Folder
		}
		if err := s.tell(book, held, flaw); err != nil {
			return err
		}
	}
	return errors.Join(s.queueTake(take), s.queueAsk(ask))
}

// asks says whether Audible is to be asked about a book now, all else being right.
func (r round) asks(book model.WaitingBook, held model.BookHeld) bool {
	return slices.Contains([]model.BookHeld{model.HeldAsk, model.HeldAway, model.HeldBusy, model.HeldAnswer}, held) &&
		due(book, r.now) && !r.now.Before(r.askFrom)
}

// busy says whether a job of the owner is about the book.
func (s *Service) busy(folder string) bool {
	return s.in.Queue.Busy(askPreview, folder) || s.in.Queue.Busy(askStore, folder) || s.in.Asks.Busy(askAudible, folder)
}

// tell keeps why a book is held, for the page.
func (s *Service) tell(book model.WaitingBook, held model.BookHeld, flaw string) error {
	if auto := noted(book); held == auto.Held && flaw == auto.Flaw {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Held, auto.Flaw = held, flaw })
}

// begun notes that the book is the owner's from now on.
func (s *Service) begun(book model.WaitingBook) error {
	if noted(book).Owner {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Owner = true })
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

// holds says whether a try that failed still keeps the book, with its files, from another.
func holds(failure model.BookTry, book model.WaitingBook, now time.Time) bool {
	return failure.End != "" && failure.Files == shown(filesOf(book)) && (failure.Again.IsZero() || now.Before(failure.Again))
}

// pauseAfter is the wait after so many failures in a row.
func pauseAfter(failures int) time.Duration {
	wait := askPause
	for i := 1; i < failures && wait < askLongest; i++ {
		wait *= 2
	}
	return min(wait, askLongest)
}

// due says whether Audible may be asked about a book again.
func due(book model.WaitingBook, now time.Time) bool {
	auto := noted(book)
	return auto.Failures == 0 || !answersFor(book) || !now.Before(auto.Asked.Add(pauseAfter(auto.Failures)))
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

// askLength asks Audible for the length of a book, by its ASIN alone, and has the next
// job queued.
func (s *Service) askLength(ctx context.Context, folder string) error {
	err := s.askedLength(ctx, folder)
	s.turn.Lock()
	s.in.auto.asking = false
	if err != nil {
		s.in.auto.askFrom = time.Now().Add(askPause)
	}
	s.turn.Unlock()
	if ctx.Err() == nil {
		s.sift("")
	}
	return err
}

// askedLength keeps the question as one without an answer before it asks: if the answer
// is lost, by a crash or a full disk, the pause holds.
func (s *Service) askedLength(ctx context.Context, folder string) error {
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
	err = s.note(folder, func(auto *model.BookAuto) {
		if auto.ASIN != asin || auto.Shop != shop {
			auto.Failures = 0
		}
		auto.ASIN, auto.Shop, auto.Asked, auto.Length, auto.Miss = asin, shop, time.Now(), 0, ""
		auto.Failures++
	})
	if err != nil {
		return err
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
		return s.note(folder, func(auto *model.BookAuto) { auto.Miss = missOf(err) })
	}
	return s.note(folder, func(auto *model.BookAuto) { auto.Failures, auto.Length = 0, max(found.Length, 0) })
}

// missOf is the label for a question without an answer.
func missOf(err error) model.BookHeld {
	switch reasonOf(err) {
	case reasonBusy:
		return model.HeldBusy
	case reasonAnswer:
		return model.HeldAnswer
	}
	return model.HeldAway
}

// take takes one book in and goes on with the next.
func (s *Service) take(ctx context.Context, folder string) error {
	book, err := s.takeSure(ctx, folder)
	resting := rest{held: model.HeldMoving}
	if errors.Is(err, errHeld) {
		resting.held = model.HeldNext // it is over already, else the look says what
	}
	if err != nil && ctx.Err() == nil && s.failed(book, err) != nil {
		resting = rest{until: time.Now().Add(askPause), held: model.HeldRetry} // the book cannot say it
	}
	s.turn.Lock()
	s.in.auto.taking = false
	if err != nil {
		s.in.auto.rest[folder] = resting
	}
	s.turn.Unlock()
	if ctx.Err() == nil {
		s.sift(folder)
	}
	return nil // the book says what went wrong
}

// failed keeps with the book why it was not taken in, and when that is tried again:
//
//	it changed or is held by now      the next round, which says why
//	its folder or library is no good  after a short pause: looking costs little
//	a fault of its own                not with these files
//	all else, such as a full disk     after a pause that grows
func (s *Service) failed(book model.WaitingBook, err error) error {
	slog.Warn("import an audiobook", "folder", book.Folder, "err", err)
	if errors.Is(err, errHeld) || errors.Is(err, errMoving) || errors.Is(err, errChanged) || errors.Is(err, errEdited) || errors.Is(err, repos.ErrNoBook) {
		return nil
	}
	failure := model.BookTry{End: model.HeldRetry, Flaw: err.Error(), Files: shown(filesOf(book)), Fails: 1}
	if last := noted(book).Try; last.Files == failure.Files {
		failure.Fails += last.Fails
	}
	wait := pauseAfter(failure.Fails)
	switch {
	case errors.Is(err, change.ErrTaken):
		failure.End, wait = model.HeldPlace, askPause
	case change.Unwritable(err):
		wait = askPause
	case errors.Is(err, change.ErrImported):
		failure.End, wait = model.HeldTwin, 0
	case errors.Is(err, errDamaged):
		failure.End, wait = model.HeldFailed, 0
	}
	if wait > 0 {
		failure.Again = time.Now().Add(wait)
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Try = failure })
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
		return book, errMoving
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
		return book, ErrNoPreview
	}
	if err := s.takeIn(planned, planned.Change.ID); err != nil {
		return book, err
	}
	slog.Info("audiobook import done", "folder", folder)
	return book, nil
}

// stillSure returns the book of a folder, or errHeld if anything holds it now.
func (s *Service) stillSure(folder string) (model.WaitingBook, error) {
	round, err := s.newRound(time.Now())
	if err != nil {
		return model.WaitingBook{BookEntry: model.BookEntry{Folder: folder}}, err
	}
	for _, book := range round.waiting {
		if book.Folder != folder {
			continue
		}
		held, _, err := round.held(book)
		if err == nil && held != "" {
			err = errHeld
		}
		return book, err
	}
	return model.WaitingBook{BookEntry: model.BookEntry{Folder: folder}}, repos.ErrNoBook
}
