// Package volumes tells which volumes of the series of audiobooks a library
// lacks and which are announced (#372). It asks Audible on request and renews
// what was asked once a week; it changes no file.
//
//	Ask ─► queue ─► Audible: series of our books, by ASIN ─► its volumes ─► kontor.db
//	Of  ◄── kontor.db alone ─► checks.Volumes
package volumes

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/audible"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/wrkit"
)

const (
	askOne jobs.Kind = "volumes.one" // Key: library and series
	askAll jobs.Kind = "volumes.all" // Key: library

	// renewAfter is how long an answer is kept before it is asked again by
	// itself.
	renewAfter = 7 * 24 * time.Hour
	// mostASINs is how many books of a series are sent to find it, one
	// request of Audible.
	mostASINs = 50
	// giveUp failures in a row take Audible for gone until the next run.
	giveUp = 3
)

// ErrNoLibrary means kontor.yaml names no such library of audiobooks.
var ErrNoLibrary = model.NotFound("no such library")

// errNoBooks means the series has no book with an ASIN, so it cannot be found.
var errNoBooks = errors.New("no book of the series has an ASIN")

// Catalogue is Audible.
type Catalogue interface {
	Books(ctx context.Context, asins []string, shop string) ([]model.ShopBook, error)
	Volumes(ctx context.Context, series, shop string) ([]model.ShopVolume, error)
}

// Library is a library of audiobooks: its catalogue and its shop, "de".
type Library struct {
	Books *repos.Books
	Shop  string
}

// Parts are what the service works with.
type Parts struct {
	Store     *repos.Volumes
	Libraries map[string]Library
	Waiting   *repos.WaitingBooks // what waits in the inbox counts as there
	Catalogue Catalogue
	Queue     *jobs.Queue
}

// Service knows the volumes of series.
type Service struct{ parts Parts }

// New returns the service.
func New(parts Parts) *Service { return &Service{parts: parts} }

// State is what is known of a series of a library.
type State struct {
	model.SeriesState
	Asked   time.Time // zero: never
	Known   bool      // there is an answer
	Waiting bool      // it is being asked
	Failed  string    // why the last ask failed, or ""
	NoASIN  bool      // no book has an ASIN: it cannot be asked
}

// shelf is what a library has of its series.
type shelf struct {
	series map[string][]model.BookEntry // by model.SeriesKey
	asins  []checks.ShelfBook           // of every book, also of no series
}

// read reads the books of a library; waiting adds those of its inbox.
func (s *Service) read(library string) (shelf, Library, error) {
	out := shelf{series: map[string][]model.BookEntry{}}
	found, ok := s.parts.Libraries[library]
	if !ok {
		return out, found, ErrNoLibrary
	}
	cards, err := found.Books.Cards()
	if err != nil {
		return out, found, err
	}
	for _, book := range cards {
		out.add(book)
	}
	return out, found, nil
}

func (sh *shelf) add(book model.BookEntry) {
	sh.asins = append(sh.asins, checks.ShelfBook{ASIN: book.ASIN})
	if len(book.Series) == 0 {
		return
	}
	if key := model.SeriesKey(book.Series[0].Name); key != "" {
		sh.series[key] = append(sh.series[key], book)
	}
}

// Of tells what is known of these series of a library, by their names. It asks
// nobody.
func (s *Service) Of(library string, names []string, now time.Time) (map[string]State, error) {
	books, _, err := s.read(library)
	if err != nil {
		return nil, err
	}
	waiting, err := s.waiting(library)
	if err != nil {
		return nil, err
	}
	asked, err := s.asked(library)
	if err != nil {
		return nil, err
	}

	out := map[string]State{}
	for _, name := range names {
		key := model.SeriesKey(name)
		of := books.series[key]
		if len(of) == 0 {
			continue
		}
		state := State{
			Waiting: s.parts.Queue.Busy(askOne, jobKey(library, key)) || s.parts.Queue.Busy(askAll, library),
			NoASIN:  len(asinsOf(of)) == 0,
		}
		if last, ok := asked[key]; ok {
			state.Asked, state.Failed = last.At, last.Failed
			if last.Answer != nil {
				ours := slices.Concat(books.asins, shelved(of), waiting[key])
				state.Known, state.SeriesState = true, checks.Volumes(*last.Answer, ours, now.Format(time.DateOnly))
			}
		}
		out[name] = state
	}
	return out, nil
}

func shelved(books []model.BookEntry) []checks.ShelfBook {
	var out []checks.ShelfBook
	for _, book := range books {
		out = append(out, checks.ShelfBook{ASIN: book.ASIN, Part: book.Series[0].Part, Title: book.Title})
	}
	return out
}

// waiting are the books of the inbox for a library, by their series.
func (s *Service) waiting(library string) (map[string][]checks.ShelfBook, error) {
	all, err := s.parts.Waiting.All()
	if err != nil {
		return nil, err
	}
	out := map[string][]checks.ShelfBook{}
	for _, w := range all {
		if w.Library != library {
			continue
		}
		book := w.Book
		if w.Draft != nil {
			book = *w.Draft
		}
		if len(book.Series) == 0 {
			continue
		}
		key := model.SeriesKey(book.Series[0].Name)
		out[key] = append(out[key], checks.ShelfBook{ASIN: book.ASIN, Part: book.Series[0].Part, Title: book.Title})
	}
	return out, nil
}

// asked are the last asks about the series of a library, by key.
func (s *Service) asked(library string) (map[string]repos.AskedSeries, error) {
	all, err := s.parts.Store.All()
	if err != nil {
		return nil, err
	}
	out := map[string]repos.AskedSeries{}
	for _, a := range all {
		if a.Library == library {
			out[a.Series] = a
		}
	}
	return out, nil
}

func jobKey(library, series string) string { return library + "\x00" + series }

// Ask queues the ask about one series, by its name.
func (s *Service) Ask(library, name string) error {
	if _, ok := s.parts.Libraries[library]; !ok {
		return ErrNoLibrary
	}
	key := model.SeriesKey(name)
	job := jobKey(library, key)
	if s.parts.Queue.Busy(askOne, job) || s.parts.Queue.Busy(askAll, library) {
		return nil
	}
	return s.parts.Queue.Add(jobs.Job{Kind: askOne, Key: job, Run: func(ctx context.Context) error {
		return s.askEach(ctx, library, []string{key}, time.Now())
	}})
}

// AskAll queues the ask about every series of a library.
func (s *Service) AskAll(library string) error {
	if _, ok := s.parts.Libraries[library]; !ok {
		return ErrNoLibrary
	}
	if s.parts.Queue.Busy(askAll, library) {
		return nil
	}
	return s.parts.Queue.Add(jobs.Job{Kind: askAll, Key: library, Run: func(ctx context.Context) error {
		books, _, err := s.read(library)
		if err != nil {
			return err
		}
		var keys []string
		for key, of := range books.series {
			if len(asinsOf(of)) > 0 {
				keys = append(keys, key)
			}
		}
		slices.Sort(keys)
		return s.askEach(ctx, library, keys, time.Now())
	}})
}

// Renew asks again what was asked over a week ago, and forgets series that
// left the shelf. It never asks about a series for the first time.
func (s *Service) Renew(ctx context.Context, now time.Time) error {
	for library := range s.parts.Libraries {
		if err := s.renew(ctx, library, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) renew(ctx context.Context, library string, now time.Time) error {
	books, _, err := s.read(library)
	if err != nil {
		return err
	}
	asked, err := s.asked(library)
	if err != nil {
		return err
	}
	// A library that is not read yet says nothing about its series.
	if len(books.asins) == 0 {
		return nil
	}

	var due []string
	for key, last := range asked {
		if len(books.series[key]) == 0 {
			if err := s.parts.Store.Drop(library, key); err != nil {
				return err
			}
			continue
		}
		if now.Sub(last.At) >= renewAfter {
			due = append(due, key)
		}
	}
	slices.SortFunc(due, func(a, b string) int { return asked[a].At.Compare(asked[b].At) })
	return s.askEach(ctx, library, due, now)
}

// askEach asks about the series, one after the other. A failure keeps the old
// answer and notes why; giveUp in a row end the run.
func (s *Service) askEach(ctx context.Context, library string, keys []string, now time.Time) error {
	books, found, err := s.read(library)
	if err != nil {
		return err
	}
	asked, err := s.asked(library)
	if err != nil {
		return err
	}

	inRow := 0
	for _, key := range keys {
		answer, err := s.find(ctx, books.series[key], found.Shop)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errNoBooks) {
			continue
		}
		last := repos.AskedSeries{Library: library, Series: key, At: now, Answer: answer}
		if err != nil {
			slog.Warn("ask about a series", "library", library, "err", err)
			last.Answer, last.Failed = asked[key].Answer, err.Error()
			inRow++
		} else {
			inRow = 0
		}
		if err := s.parts.Store.Put(last); err != nil {
			return err
		}
		if inRow == giveUp {
			break
		}
	}
	return nil
}

func asinsOf(books []model.BookEntry) []string {
	var out []string
	for _, book := range books {
		if book.ASIN != "" && len(out) < mostASINs {
			out = append(out, book.ASIN)
		}
	}
	return out
}

// find asks for the series our books are in, then for its volumes.
func (s *Service) find(ctx context.Context, books []model.BookEntry, shop string) (*model.SeriesAnswer, error) {
	asins := asinsOf(books)
	if len(asins) == 0 {
		return nil, errNoBooks
	}
	there, err := s.parts.Catalogue.Books(ctx, asins, shop)
	if err != nil {
		return nil, err
	}
	series := choose(books, there)
	if series == "" {
		return nil, errNoSeries
	}

	volumes, err := s.parts.Catalogue.Volumes(ctx, series, shop)
	if err != nil {
		return nil, err
	}
	out := &model.SeriesAnswer{Volumes: volumes}
	for _, book := range there {
		in := slices.ContainsFunc(book.Series, func(of model.ShopSeries) bool { return of.ASIN == series })
		if in && book.Language != "" && !slices.Contains(out.Languages, book.Language) {
			out.Languages = append(out.Languages, book.Language)
		}
	}
	return out, nil
}

// errNoSeries is said as Audible's own answer is, which web knows the words of.
var errNoSeries = errors.New("audible series: " + audible.ErrNoSeries.Error())

// candidate is a series at Audible some of our books are in.
type candidate struct {
	asin   string
	named  int // 1: it has the name of ours
	agrees int // books whose number is ours
	books  int
}

func (c candidate) beats(o candidate) bool {
	switch {
	case c.named != o.named:
		return c.named > o.named
	case c.agrees != o.agrees:
		return c.agrees > o.agrees
	case c.books != o.books:
		return c.books > o.books
	}
	return c.asin < o.asin
}

// choose picks the series at Audible that is ours: a book may be in several
// ("Discworld" and "City Watch"), which number their books differently.
func choose(ours []model.BookEntry, there []model.ShopBook) string {
	part := map[string]string{}
	for _, book := range ours {
		part[book.ASIN] = book.Series[0].Part
	}
	name := wrkit.TitleKey(ours[0].Series[0].Name)

	found := map[string]*candidate{}
	for _, book := range there {
		for _, series := range book.Series {
			c := found[series.ASIN]
			if c == nil {
				c = &candidate{asin: series.ASIN}
				found[series.ASIN] = c
			}
			c.books++
			if wrkit.TitleKey(series.Name) == name {
				c.named = 1
			}
			if series.Part != "" && series.Part == part[book.ASIN] {
				c.agrees++
			}
		}
	}

	var best *candidate
	for _, c := range found {
		if c.asin != "" && (best == nil || c.beats(*best)) {
			best = c
		}
	}
	if best == nil {
		return ""
	}
	return best.asin
}
