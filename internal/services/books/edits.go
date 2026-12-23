package books

import (
	"reflect"
	"strings"

	"kontor/internal/model"
)

// Edits are the fields the owner changed on a page, with what he wrote. A page
// may be old: what it only showed says nothing, so all else stays as stored.
//
//	window 1: narrators "" ─► "Bob"
//	window 2: year "" ─► "2020", still shows narrators "" ─► Bob, 2020
type Edits map[BookField]string

// The fields of the form. A choice of the series takes its part along.
const (
	FieldTitle     BookField = "title"
	FieldAuthors   BookField = "authors"
	FieldNarrators BookField = "narrators"
	FieldSeries    BookField = "series"
	FieldPart      BookField = "part"
	FieldYear      BookField = "year"
	FieldASIN      BookField = "asin"
	FieldLanguage  BookField = "language"
	FieldAbout     BookField = "about"
)

// on puts the edits into a book.
func (e Edits) on(b model.Book) model.Book {
	var series model.BookSeries
	if len(b.Series) > 0 {
		series = b.Series[0]
	}
	for name, text := range e {
		value := strings.Join(strings.Fields(text), " ")
		switch name {
		case FieldTitle:
			b.Title = value
		case FieldAuthors:
			b.Authors = People(value)
		case FieldNarrators:
			b.Narrators = People(value)
		case FieldSeries:
			series.Name = value
		case FieldPart:
			series.Part = value
		case FieldYear:
			b.Date = value
		case FieldASIN:
			b.ASIN = strings.ToUpper(value)
		case FieldLanguage:
			b.Language = value
		case FieldAbout:
			b.Description = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
		}
	}
	if !e.has(FieldSeries) {
		return b
	}
	b.Series = nil
	if series != (model.BookSeries{}) {
		b.Series = []model.BookSeries{series}
	}
	return b
}

// has says whether a field to choose was changed by hand.
func (e Edits) has(name BookField) bool {
	_, there := e[name]
	if name == FieldSeries && !there {
		_, there = e[FieldPart]
	}
	return there
}

// Save keeps the edits, also while Audible is asked or a preview is made.
func (s *Service) Save(folder string, edits Edits) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	_, err := s.save(folder, edits)
	return err
}

// save comes first in all the owner asks for: refused or not, what he typed
// is kept. The caller holds turn until the job is queued, so no other request
// changes the fields in between.
func (s *Service) save(folder string, edits Edits) (Arrival, error) {
	found, err := s.Arrival(folder)
	if err != nil || len(edits) == 0 {
		return found, err
	}
	if found.Storing || found.Open != 0 {
		return found, ErrNotNow // it leaves the inbox as its preview says
	}
	err = s.in.Waiting.Change(folder, func(book *model.WaitingBook) error {
		redraft(book, edits.on(book.Wanted()))
		return nil
	})
	if err != nil {
		return found, err
	}
	return s.Arrival(folder)
}

// redraft gives a book another draft. The preview showed something else,
// unless nothing changed.
func redraft(book *model.WaitingBook, draft model.Book) {
	if !reflect.DeepEqual(book.Wanted(), draft) {
		book.Draft, book.Plan = &draft, 0
	}
}
