// Package volumes tells which volumes of the series of audiobooks a library
// lacks and which are announced (#372). It asks Audible on request and renews
// what was asked once a week; it changes no file.
//
//	Ask ─► queue ─► Audible: series of our books, by ASIN ─► its volumes ─► kontor.db
//	Of  ◄── kontor.db alone ─► checks.Volumes
package volumes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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
	Rows    []model.SeriesState // one per series at Audible
	Asked   time.Time           // zero: never
	Known   bool                // there is an answer
	Waiting bool                // it is being asked
	Failed  string              // why the last ask failed, or ""
	NoASIN  bool                // no book has an ASIN: it cannot be asked
}

// shelf is what a library has of its series.
type shelf struct {
	series map[string][]model.BookEntry // by model.SeriesKey
	asins  []checks.ShelfBook           // of every book, also of no series
}

// read reads the books on the shelves of a library.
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
	waiting, waitingASINs, err := s.waiting(library)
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
				ours := slices.Concat(books.asins, waitingASINs, shelved(of), waiting[key])
				state.Known, state.Rows = true, checks.Volumes(*last.Answer, ours, now.Format(time.DateOnly))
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

// waiting are the books of the inbox for a library, by their series, and the
// ASIN of each, as of the shelf.
func (s *Service) waiting(library string) (bySeries map[string][]checks.ShelfBook, asins []checks.ShelfBook, err error) {
	all, err := s.parts.Waiting.All()
	if err != nil {
		return nil, nil, err
	}
	bySeries = map[string][]checks.ShelfBook{}
	for _, w := range all {
		if w.Library != library {
			continue
		}
		book := w.Book
		if w.Draft != nil {
			book = *w.Draft
		}
		asins = append(asins, checks.ShelfBook{ASIN: book.ASIN})
		if len(book.Series) == 0 {
			continue
		}
		key := model.SeriesKey(book.Series[0].Name)
		bySeries[key] = append(bySeries[key], checks.ShelfBook{ASIN: book.ASIN, Part: book.Series[0].Part, Title: book.Title})
	}
	return bySeries, asins, nil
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
		if err := s.oldestFirst(library, keys); err != nil {
			return err
		}
		return s.askEach(ctx, library, keys, time.Now())
	}})
}

// oldestFirst orders series by when they were asked about, those never asked
// first: a run an outage ends goes on where it has not been.
func (s *Service) oldestFirst(library string, keys []string) error {
	asked, err := s.asked(library)
	if err != nil {
		return err
	}
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(asked[a].At.Compare(asked[b].At), strings.Compare(a, b))
	})
	return nil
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
// answer and notes why; giveUp outages in a row end the run. A series Audible
// does not know is no outage.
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
		}
		if err != nil && !errors.Is(err, audible.ErrNoSeries) {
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
		if book.ASIN != "" {
			out = append(out, book.ASIN)
		}
	}
	return out
}

// find asks for the series our books are in, then for their volumes.
func (s *Service) find(ctx context.Context, books []model.BookEntry, shop string) (*model.SeriesAnswer, error) {
	asins := asinsOf(books)
	if len(asins) == 0 {
		return nil, errNoBooks
	}
	there, err := s.parts.Catalogue.Books(ctx, asins, shop)
	if err != nil {
		return nil, err
	}

	out := &model.SeriesAnswer{}
	for _, series := range choose(books, there) {
		volumes, err := s.parts.Catalogue.Volumes(ctx, series.ASIN, shop)
		if errors.Is(err, audible.ErrNoSeries) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, model.ShopRow{Name: series.Name, Languages: languages(there, series.ASIN), Volumes: volumes})
	}
	if len(out.Rows) == 0 {
		return nil, errNoSeries
	}
	return out, nil
}

// languages are those of our books in a series, as Audible names them.
func languages(there []model.ShopBook, series string) []string {
	var out []string
	for _, book := range there {
		if isIn(book, series) && book.Language != "" && !slices.Contains(out, book.Language) {
			out = append(out, book.Language)
		}
	}
	return out
}

func isIn(book model.ShopBook, series string) bool {
	return slices.ContainsFunc(book.Series, func(of model.ShopSeries) bool { return of.ASIN == series })
}

// errNoSeries is said as Audible's own answer is, which web knows the words of.
var errNoSeries = fmt.Errorf("audible series: %w", audible.ErrNoSeries)

// How the name of a series at Audible goes with ours: "Water", "Water: Ebb".
const (
	nameHolds = iota + 1
	nameIs
)

// candidate is a series at Audible some of our books are in.
type candidate struct {
	series model.ShopSeries
	named  int // nameIs, nameHolds or neither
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
	return c.series.ASIN < o.series.ASIN
}

// choose picks the series at Audible our books are in, as few as hold them
// all: the one most ours, then the best for the books left over.
//
//	"Water: Ebb" {5, 6}, "Water: Flood" {55}, "Fives" {5}  ─► Ebb, Flood
func choose(ours []model.BookEntry, there []model.ShopBook) []model.ShopSeries {
	part := map[string]string{}
	for _, book := range ours {
		part[book.ASIN] = book.Series[0].Part
	}
	name := wrkit.TitleKey(ours[0].Series[0].Name)

	var out []model.ShopSeries
	left := there
	for {
		best := pick(left, name, part)
		if best == nil {
			return out
		}
		out = append(out, best.series)
		left = slices.DeleteFunc(slices.Clone(left), func(book model.ShopBook) bool { return isIn(book, best.series.ASIN) })
	}
}

func naming(series, ours string) int {
	switch key := wrkit.TitleKey(series); {
	case key == ours:
		return nameIs
	case strings.Contains(key, ours):
		return nameHolds
	}
	return 0
}

// pick returns the series that is most ours among those of these books, or
// nil. name is ours as wrkit.TitleKey, part our numbers by ASIN.
func pick(books []model.ShopBook, name string, part map[string]string) *candidate {
	found := map[string]*candidate{}
	for _, book := range books {
		for _, series := range book.Series {
			c := found[series.ASIN]
			if c == nil {
				c = &candidate{series: series}
				found[series.ASIN] = c
			}
			c.books++
			c.named = max(c.named, naming(series.Name, name))
			if series.Part != "" && series.Part == part[book.ASIN] {
				c.agrees++
			}
		}
	}

	var best *candidate
	for asin, c := range found {
		if asin != "" && (best == nil || c.beats(*best)) {
			best = c
		}
	}
	return best
}
