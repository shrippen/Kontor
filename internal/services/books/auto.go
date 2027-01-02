package books

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/audnexus"
	"kontor/internal/files/scan"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// A sure book is taken in without the owner (G-06), as an album in auto is:
// every audio file names the same ASIN, title and authors, and the length is
// within a minute of what Audible says (held.go).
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
	// askPause is one beat of Watch: the wait after a question without an answer, and
	// after a book that could not be taken in, is over at the next look, the one after
	// that, the fourth. After a question the first holds for all others too.
	askPause = watch.Every
	// askEarly is how much shorter a wait is than its beats, as it begins after one.
	askEarly = askPause / 2
	// askLongest is the longest such wait.
	askLongest = 24 * time.Hour
)

var (
	// errHeld means something holds the book by now: the next look says what.
	errHeld = errors.New("the book is not sure any more")
	// errMoving means somebody writes to the files; the next pass knows more.
	errMoving = errors.New("the files of the book still change")
	// errInbox means the inbox is away or shut, for all books: they wait until it is back.
	errInbox = errors.New("the inbox cannot be read")
)

// auto is what the rounds share. No way out of a job may lead to the same one at once,
// also when nothing can be stored: askFrom, stop and rest hold without the database.
type auto struct {
	taking, asking bool
	askFrom        time.Time       // Audible is left alone until then
	stop           model.BookTry   // one that could not be stored: nothing is taken in until its Stop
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
	now := s.in.now()
	s.turn.Lock()
	maps.DeleteFunc(s.in.auto.rest, func(_ string, one rest) bool { return !now.Before(one.until) })
	s.turn.Unlock()
	s.sift("")
}

// sift is sifted with its failure told: nobody waits for it.
func (s *Service) sift(over string) {
	if err := s.sifted(s.in.now(), over); err != nil {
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

	s.in.auto.longer(&round)
	var next turns
	var kept []model.MarkedBook
	for _, book := range round.waiting {
		if s.shelves[book.Library] == nil || book.Folder != over && s.busy(book.Folder) {
			continue
		}
		held, flaw, err := round.held(book)
		if err != nil {
			return err
		}
		var also model.BookHeld // keeps from being taken in; all that is noted goes by held
		if resting, rests := s.in.auto.rest[book.Folder]; held == "" && rests {
			held = resting.held
		} else if held == "" && now.Before(round.stop.Stop) {
			held, flaw = model.HeldRetry, round.stop.Flaw
		} else if held == "" {
			held, also = model.HeldNext, next.sure(book, round.marks)
		} else if round.asks(book, held) {
			next.ask(book)
		}
		kept = append(kept, round.remark(book, held)...)
		if err := errors.Join(s.tell(book, cmp.Or(also, held), flaw), s.settleHeld(book, held, round.marks), s.keepBars(book, round.marks)); err != nil {
			return err
		}
	}
	return errors.Join(s.keep(kept), s.queueTake(next.taken.Folder), s.queueAsk(next.asked.Folder))
}

// longer adds the pauses the database does not know of.
func (a *auto) longer(r *round) {
	if a.stop.Stop.After(r.stop.Stop) {
		r.stop = a.stop
	}
	if a.askFrom.After(r.askFrom) {
		r.askFrom = a.askFrom
	}
}

// turns are the books whose turn is next, of all that were looked at; none has no Folder.
type turns struct{ taken, asked model.WaitingBook }

// sure takes its turn for a book that nothing holds, unless the marks also do: then it
// says why.
func (t *turns) sure(book model.WaitingBook, known marks) model.BookHeld {
	why := known.also(book)
	if why == "" {
		t.take(book)
	}
	return why
}

func (t *turns) take(book model.WaitingBook) {
	if t.taken.Folder == "" || sooner(book, t.taken) {
		t.taken = book
	}
}

func (t *turns) ask(book model.WaitingBook) {
	if t.asked.Folder == "" || askedAt(book).Before(askedAt(t.asked)) {
		t.asked = book
	}
}

// sooner says whether a sure book has its turn before another: the one that failed less
// often, then the one that waits longer. So one that always fails is in nobody's way.
func sooner(book, other model.WaitingBook) bool {
	return cmp.Or(cmp.Compare(failsOf(book), failsOf(other)), noted(book).Try.Again.Compare(noted(other).Try.Again)) < 0
}

// askedAt is when Audible was last asked about a book in vain; zero, the first in turn,
// if it never was.
func askedAt(book model.WaitingBook) time.Time {
	if auto := noted(book); auto.Failures > 0 && answersFor(book) {
		return auto.Asked
	}
	return time.Time{}
}

// asks says whether Audible is to be asked about a book now, all else being right.
func (r round) asks(book model.WaitingBook, held model.BookHeld) bool {
	return slices.Contains([]model.BookHeld{model.HeldAsk, model.HeldAway, model.HeldBusy, model.HeldAnswer}, held) &&
		due(book, r.now) && !r.now.Before(r.askFrom)
}

// busy says whether a job of the owner is about the book.
func (s *Service) busy(folder string) bool {
	return s.in.Queue.Busy(askPreview, folder) || s.in.Queue.Busy(askStore, folder) || s.in.Queue.Busy(askLane, folder) ||
		s.in.Asks.Busy(askAudible, folder) || s.in.Asks.Busy(askMusicBrainz, folder)
}

// tell keeps why a book is held, for the page.
func (s *Service) tell(book model.WaitingBook, held model.BookHeld, flaw string) error {
	if auto := noted(book); held == auto.Held && flaw == auto.Flaw {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Held, auto.Flaw = held, flaw })
}

// settleHeld notes with a book that is held which it is, and whose: what comes into its folder
// later, or becomes of its files there, is judged by that.
func (s *Service) settleHeld(book model.WaitingBook, held model.BookHeld, known marks) error {
	auto := noted(book)
	why, of := known.held(book)
	if of == "" && why == model.HeldOwner {
		held = why // he may give its files an ASIN next: then nothing else tells
	}
	if held != model.HeldOwner && held != model.HeldTried {
		return nil
	}
	owner := auto.Owner || held == model.HeldOwner
	if of = cmp.Or(auto.Of, of, asinOf(book)); owner == auto.Owner && of == auto.Of {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Owner, auto.Of = owner, of })
}

// begun notes that the book is the owner's from now on, wherever it lies.
func (s *Service) begun(book model.WaitingBook) error {
	if err := s.keep(s.all(book, model.HeldOwner)); err != nil {
		return err
	}
	of := asinOf(book)
	if auto := noted(book); auto.Owner && auto.Of == of {
		return nil
	}
	return s.note(book.Folder, func(auto *model.BookAuto) { auto.Owner, auto.Of = true, of })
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
	return failure.End != "" && failure.Files == Shown(FilesOf(book)) && (failure.Again.IsZero() || now.Before(failure.Again))
}

// pauseAfter is the wait after so many failures in a row.
func pauseAfter(failures int) time.Duration {
	wait := askPause
	for i := 1; i < failures && wait < askLongest; i++ {
		wait *= 2
	}
	return min(wait, askLongest) - askEarly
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

// resting says whether the owner has yet to let books be taken in again, after a
// copy of the database was put back.
func (s *Service) resting() (bool, error) {
	for _, library := range s.shelves {
		if library.Changes != nil {
			return library.Changes.Resting() // of all libraries alike
		}
	}
	return false, nil
}

func (s *Service) queueTake(folder string) error {
	if folder == "" || s.in.auto.taking {
		return nil
	}
	if resting, err := s.resting(); err != nil || resting {
		return err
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
// job queued. An answer is kept with the waiting book: one per ASIN and shop.
func (s *Service) askLength(ctx context.Context, folder string) error {
	err := s.askedLength(ctx, folder)
	s.turn.Lock()
	s.in.auto.asking = false
	if err != nil {
		s.in.auto.askFrom = s.in.now().Add(pauseAfter(1))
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
		auto.ASIN, auto.Shop, auto.Asked, auto.Length, auto.Miss = asin, shop, s.in.now(), 0, ""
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
	if err := s.dropJoined(folder); err != nil {
		slog.Warn("tidy what was joined", "err", err)
	}
	book, err := s.takeSure(ctx, folder)
	resting := rest{held: model.HeldMoving}
	if errors.Is(err, errHeld) {
		resting.held = model.HeldNext // it is over already, else the look says what
	}
	var stop model.BookTry // what the book cannot say
	var kept error
	switch {
	case ctx.Err() != nil:
	case err == nil:
		kept = errors.Join(s.freed(), s.dropJoined(""))
	default:
		var failure model.BookTry
		if failure, kept = s.failed(book, err); kept != nil {
			stop = failure
			resting = rest{until: s.in.now().Add(pauseAfter(1)), held: model.HeldRetry}
		}
		kept = errors.Join(kept, s.dropJoined(""))
	}
	if kept != nil {
		slog.Error("keep what became of an audiobook", "folder", folder, "err", kept)
	}

	s.turn.Lock()
	s.in.auto.taking = false
	if err != nil {
		s.in.auto.rest[folder] = resting
	}
	if err == nil || !stop.Stop.IsZero() {
		s.in.auto.stop = stop
	}
	s.turn.Unlock()
	if ctx.Err() == nil {
		s.sift(folder)
	}
	return nil // the book says what went wrong
}

// takeSure makes the preview of a book and takes it in, if it is still sure then:
// joining its files takes long.
func (s *Service) takeSure(ctx context.Context, folder string) (model.WaitingBook, error) {
	book, err := s.stillSure(folder)
	if err != nil {
		return book, err
	}
	now := s.shelves[book.Library].unit(ctx, folder)
	if now.err != nil {
		return book, s.unseen(book, now.err)
	}
	if !now.quiet(time.Now().Add(-s.in.Quiet)) {
		return book, errMoving
	}
	if err := s.trying(book); err != nil {
		return book, err
	}
	if err := s.roomFor(book); err != nil {
		return book, err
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

// unseen says why the folder of a book cannot be read: it alone went away, as when the
// owner took it, or all of the inbox did, or nobody may look into it.
func (s *Service) unseen(book model.WaitingBook, err error) error {
	lib := s.shelves[book.Library]
	// The folder of the library as the disk writes it, not as the settings do:
	// "auto/Audiobooks" of "auto/Audiobooks/Fog".
	top := book.Folder
	if up := path.Dir(top); up != model.LaneAuto {
		top = up
	}
	there, look := scan.Exists(lib.Folders, model.Place{Root: model.RootInbox, Rel: top})
	if errors.Is(err, fs.ErrNotExist) && look == nil && there {
		return errMoving
	}
	return fmt.Errorf("%w: %w", errInbox, err)
}

// stillSure returns the book of a folder, or errHeld if anything holds it now.
func (s *Service) stillSure(folder string) (model.WaitingBook, error) {
	round, err := s.newRound(s.in.now())
	if err != nil {
		return model.WaitingBook{BookEntry: model.BookEntry{Folder: folder}}, err
	}
	for _, book := range round.waiting {
		if book.Folder != folder {
			continue
		}
		held, _, err := round.held(book)
		if err == nil && cmp.Or(held, round.marks.also(book)) != "" {
			err = errHeld
		}
		return book, err
	}
	return model.WaitingBook{BookEntry: model.BookEntry{Folder: folder}}, repos.ErrNoBook
}
