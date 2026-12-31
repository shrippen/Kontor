package books

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// Kinds of jobs, each of one folder.
const (
	askPreview jobs.Kind = "preview"
	askStore   jobs.Kind = "store"
	askTidy    jobs.Kind = "tidy"
	askRecheck jobs.Kind = "recheck"
)

var (
	// ErrReadOnly means nothing is taken in now: the read-only switch is on.
	ErrReadOnly = model.Unavailable("storing is off")
	// ErrNotNow means a preview or an import of the book waits or runs.
	ErrNotNow = model.Unavailable("the book is being worked on")
	// ErrNoPlan means the page showed another preview than the newest.
	ErrNoPlan = model.Unavailable("not the newest preview of this book")
	// ErrNoPreview means there is none any more.
	ErrNoPreview = fmt.Errorf("%w: there is none", ErrNoPlan)
	// ErrProblem means the folder cannot become one book as it is.
	ErrProblem = model.Unavailable("this folder is not one book")
	// ErrDraft means a field of the owner cannot be right.
	ErrDraft = model.BadInput("a field of the book is wrong")
	// ErrSeries means the name of the series ends in another number than its part.
	ErrSeries = fmt.Errorf("%w: a series with two numbers", ErrDraft)
	// ErrPartList means a part would read as several.
	ErrPartList = model.BadInput("a part of a series cannot hold a semicolon")
	// ErrLate means what was typed is not kept: the book leaves the inbox.
	ErrLate = fmt.Errorf("%w: it is taken in as its preview says", ErrNotNow)
)

var (
	draftYear = regexp.MustCompile(`^[1-9]\d{3}$`)
	draftASIN = regexp.MustCompile(`^[A-Z0-9]{10}$`)
)

// IsASIN says whether a text has the form of an ASIN.
func IsASIN(text string) bool { return draftASIN.MatchString(text) }

// percent is how the progress of a joining counts.
const percent = 100

// Arrival is a waiting book with what is going on with it.
type Arrival struct {
	model.WaitingBook
	Joins     bool              // several files, or one that is no m4b, become one
	Building  bool              // its preview waits or is made
	Storing   bool              // its import waits or runs
	Moving    bool              // its move to the other lane waits or runs
	Lane      string            // of the inbox: model.LaneAuto or model.LanePreview
	Failed    error             // why the last of them failed, or nil
	Change    *model.Change     // its preview, to take in; nil: none
	Open      int64             // the import that is not over, e.g. stuck; or 0
	Twins     []Twin            // books of the libraries with the same ASIN
	Writes    bool              // books are taken in now
	Unheard   []string          // audio in hidden folders: not in the m4b, but going to the trash
	Aside     []string          // the other hidden files
	Asking    bool              // a service is asked about it
	AskedOf   model.BookService // which one, now or last
	Unasked   Reason            // why that failed the last time, or ""
	Asks      bool              // a service can be asked now
	Mix       *Mix              // what its files name, if that may be several books
	Unready   Unready           // why its preview cannot be taken in now, or ""
	Goal      string            // where the m4b goes by the path rules, "" if the tags do not tell
	unscanned bool              // the last scan of a library failed
}

// Twin is a book of a library.
type Twin struct{ Library, Folder string }

// Arrivals are all waiting books, as the list shows them.
func (s *Service) Arrivals() ([]Arrival, error) {
	if s.in == nil {
		return nil, nil
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return nil, err
	}
	var out []Arrival
	for _, book := range waiting {
		one, err := s.arrival(book.Folder)
		if errors.Is(err, ErrNoBook) {
			continue // just taken in, or its library is no longer in kontor.yaml
		}
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// Waiting is how many books Arrivals lists, by whose turn each is.
func (s *Service) Waiting() (model.Count, error) {
	arrivals, err := s.Arrivals()
	var out model.Count
	for _, a := range arrivals {
		out.Waits(a.Stage())
	}
	return out, err
}

// Arrival is one waiting book, or ErrNoBook.
func (s *Service) Arrival(folder string) (Arrival, error) {
	if s.in == nil {
		return Arrival{}, ErrNoBook
	}
	out, err := s.arrival(folder)
	if err != nil {
		return out, err
	}
	out.Twins, err = s.twins(out.Wanted().ASIN)
	return out, err
}

func (s *Service) arrival(folder string) (Arrival, error) {
	// The queue comes first: a job that ends in between has stored by then what
	// is read below. The other way round it would seem to have done nothing.
	queue := s.in.Queue
	out := Arrival{Building: queue.Busy(askPreview, folder), Storing: queue.Busy(askStore, folder), Moving: queue.Busy(askLane, folder),
		Lane: laneOf(folder), Writes: queue.Serving()}
	service := s.in.askedOf(folder)
	asking := s.in.Asks.Busy(askKind(service), folder)
	book, err := s.in.Waiting.Get(folder)
	if err != nil {
		return out, err
	}
	lib := s.shelves[book.Library]
	if lib == nil {
		return out, ErrNoBook
	}
	out.WaitingBook, out.Joins, out.Mix, out.Unready = book, joins(book), mixOf(book), unready(lib.known())
	out.unscanned = s.scanFailed()
	out.Asking, out.Asks, out.Unasked = asking, s.in.Asks.Serving(), reasonOf(s.in.Asks.Err(askKind(service), folder))
	out.AskedOf = service
	out.Unheard, out.Aside = aside(book)
	if wanted := out.Wanted(); wanted.Title != "" && len(wanted.Authors) > 0 {
		out.Goal, _ = lib.Place(wanted) // "" also if a rule lacks a tag
	}
	out.Failed = cmp.Or(queue.Err(askLane, book.Folder), queue.Err(askPreview, book.Folder), GivenUp(queue, askStore, book.Folder))
	if book.Plan == 0 {
		// An undo may have stuck halfway: that is no book yet.
		id, state, err := s.shelves[book.Library].Changes.Tried(book.Folder)
		if state.Open() {
			out.Open = id
		}
		return out, err
	}
	// The failure of an older preview says nothing of this one.
	var failed *storeError
	if errors.As(queue.Err(askStore, book.Folder), &failed) && failed.plan == book.Plan {
		out.Failed = failed.error
	}

	planned, err := s.shelves[book.Library].Changes.Get(book.Plan)
	switch {
	case errors.Is(err, repos.ErrNoChange):
	case err != nil:
		return out, err
	case planned.State == model.StatePlanned:
		out.Change = &planned
	case planned.State.Open():
		out.Open = planned.ID
	}
	return out, nil
}

// GivenUp is jobs.ErrGivenUp if the job was given up after restarts, else nil.
func GivenUp(queue *jobs.Queue, kind jobs.Kind, key string) error {
	if err := queue.Err(kind, key); errors.Is(err, jobs.ErrGivenUp) {
		return err
	}
	return nil
}

// Held says why the book is not taken in by itself, or "" if the page shows that
// anyway or nothing would be.
func (a Arrival) Held() model.BookHeld {
	auto := noted(a.WaitingBook)
	switch {
	case a.Lane == model.LanePreview, a.Problem != "", a.Mix != nil, a.Open != 0, a.Change != nil && (auto.Owner || a.Change.Origin != model.OriginAuto):
		return "" // a preview of Kontor's own says nothing of the doubt that came after it
	case auto.Owner, a.Draft != nil:
		return model.HeldOwner // told at once, before the next round
	case auto.Held == model.HeldShown, auto.Held == model.HeldNext && !a.Writes:
		return ""
	}
	return auto.Held
}

// HeldByAny says whether a book of a library holds it that can be any.
func (a Arrival) HeldByAny() bool {
	return slices.Contains([]model.BookHeld{model.HeldCare, model.HeldName, model.HeldAuthor}, a.Held())
}

// HeldMore is what Held says no more than, such as an error; or "".
func (a Arrival) HeldMore() string {
	if auto := noted(a.WaitingBook); auto.Held == a.Held() {
		return auto.Flaw
	}
	return ""
}

// aside parts the hidden files of a book into audio nobody would hear of, and others.
func aside(book model.WaitingBook) (unheard, others []string) {
	for _, name := range book.Hidden {
		if scan.Music(name) && !Hidden(model.File{Name: name}) {
			unheard = append(unheard, name)
		} else {
			others = append(others, name)
		}
	}
	return unheard, others
}

// twins are the books the libraries have with this ASIN.
func (s *Service) twins(asin string) ([]Twin, error) {
	if asin == "" {
		return nil, nil
	}
	var out []Twin
	for _, name := range s.names {
		cards, err := s.shelves[name].Books.Cards()
		if err != nil {
			return nil, err
		}
		for _, book := range cards {
			if strings.EqualFold(book.ASIN, asin) {
				out = append(out, Twin{Library: name, Folder: book.Folder})
			}
		}
	}
	return out, nil
}

// free makes sure something can be asked for the book.
func (a Arrival) free() error {
	switch {
	case !a.Writes:
		return ErrReadOnly
	case a.Problem != "":
		return ErrProblem
	case a.Building || a.Storing || a.Moving || a.Open != 0:
		return ErrNotNow
	}
	return nil
}

// AskPreview keeps the edits and queues the preview of the book.
func (s *Service) AskPreview(folder string, edits Edits) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	found, err := s.save(folder, edits)
	if err == nil {
		err = found.free()
	}
	// Tags nobody has read yet would be lost.
	if err == nil && !heard(found.WaitingBook) {
		err = ErrNotNow
	}
	if err == nil {
		err = fitsNew(found.Wanted())
	}
	if err == nil {
		err = s.in.Waiting.SetPlan(folder, found.Work, 0)
	}
	if err != nil {
		return err
	}
	return jobs.AddData(s.in.Queue, askPreview, folder, struct{}{}, s.previewWork)
}

// Complete checks what the owner entered. Nothing is corrected or guessed.
func Complete(book model.Book) error {
	switch {
	case book.Title == "", len(book.Authors) == 0:
		return ErrDraft
	case book.Date != "" && !draftYear.MatchString(book.Date):
		return ErrDraft
	case book.ASIN != "" && !draftASIN.MatchString(book.ASIN):
		return ErrDraft
	}
	for _, series := range book.Series {
		if series.Name == "" {
			return ErrDraft // a part of nothing
		}
		// The shelf would show one of the two.
		if _, number := model.SplitSeries(series.Name); number != "" {
			return ErrSeries
		}
	}
	return nil
}

// fitsNew is Complete for a book of the inbox. A part with a semicolon would
// read as two: "1;7". Not part of Complete, as a book on the shelf may have
// such a part and must stay open to other changes.
func fitsNew(book model.Book) error {
	if len(book.Series) > 0 && strings.Contains(book.Series[0].Part, ";") {
		return ErrPartList
	}
	return Complete(book)
}

// AskStore queues the import of the preview the owner saw. It refuses files
// that name different books: only StoreMixed takes these in.
func (s *Service) AskStore(folder string, id int64) error { return s.StoreMixed(folder, id, "") }

// StoreMixed is AskStore after the owner said that the files are one book.
// shown is the Seen of the Mix he was shown.
func (s *Service) StoreMixed(folder string, id int64, shown string) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	found, err := s.Arrival(folder)
	if err == nil && found.Storing && found.Plan == id {
		return nil // pressed twice
	}
	if err == nil {
		err = found.free()
	}
	if err != nil {
		return err
	}
	if found.Change == nil {
		return ErrNoPreview
	}
	if found.Change.ID != id {
		return ErrNoPlan
	}
	if !heard(found.WaitingBook) {
		return ErrNotNow // the pass reads it again
	}
	if found.Mix != nil && found.Mix.Seen() != shown {
		return ErrMixed
	}
	if err := s.begun(found.WaitingBook); err != nil {
		return err
	}
	return jobs.AddData(s.in.Queue, askStore, folder, keptStore{ID: id, Shown: shown}, s.storeWork)
}

// takeIn is the job behind AskStore. A crash before the book leaves the list
// is made good by the next pass: its folder is gone.
func (s *Service) takeIn(book Arrival, id int64) error {
	if err := s.shelves[book.Library].Changes.Apply(id); err != nil {
		return &storeError{error: err, plan: id}
	}
	return s.entered(book)
}

// entered takes a book that is in the library off the list.
func (s *Service) entered(book Arrival) error {
	if err := s.keepTaken(book.WaitingBook); err != nil {
		return err
	}
	return s.in.Waiting.Drop(book.Folder)
}

// takeSaid is takeIn with what the owner said yes to, "" if nothing was asked.
func (s *Service) takeSaid(book Arrival, id int64, shown string) error {
	s.in.agree(id, shown)
	defer s.in.done(id)
	return s.takeIn(book, id)
}

// storeError is why a preview was not taken in.
type storeError struct {
	error
	plan int64
}

func (e *storeError) Unwrap() error { return e.error }

// StopPreview ends the preview of a book that waits or is made.
func (s *Service) StopPreview(folder string) {
	if s.in != nil {
		s.in.Queue.Stop(askPreview, folder)
	}
}

// Joining says how far the preview of a book is, in percent; Total is 0 while
// that is not known.
func (s *Service) Joining(folder string) (Progress, error) {
	found, err := s.Arrival(folder)
	if err != nil {
		return Progress{}, err
	}
	s.in.mu.Lock()
	defer s.in.mu.Unlock()
	out := s.in.joined[folder]
	out.Running = found.Building
	if found.Failed != nil && !found.Building {
		out.Err = found.Failed.Error()
	}
	return out, nil
}

func (in *inbox) joining(folder string, done, all time.Duration) {
	if all <= 0 {
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.joined[folder] = Progress{Read: min(percent, int(done*percent/all)), Total: percent}
}

// asking notes which service is asked about a book.
func (in *inbox) asking(folder string, service model.BookService) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.asked[folder] = service
}

func (in *inbox) askedOf(folder string) model.BookService {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.asked[folder]
}

func (in *inbox) forget(folder string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	delete(in.joined, folder)
}
