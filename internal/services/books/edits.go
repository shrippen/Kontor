package books

import (
	"reflect"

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
	FieldSubtitle  BookField = "subtitle"
	FieldAuthors   BookField = "authors"
	FieldNarrators BookField = "narrators"
	FieldSeries    BookField = "series"
	FieldPart      BookField = "part"
	FieldYear      BookField = "year"
	FieldPublisher BookField = "publisher"
	FieldASIN      BookField = "asin"
	FieldLanguage  BookField = "language"
	FieldAbout     BookField = "about"
)

// On puts the edits into a book.
func (e Edits) On(b model.Book) model.Book {
	var series model.BookSeries
	if len(b.Series) > 0 {
		series = b.Series[0]
	}
	for name, text := range e {
		switch name {
		case FieldTitle:
			b.Title = text
		case FieldSubtitle:
			b.Subtitle = text
		case FieldPublisher:
			b.Publisher = text
		case FieldAuthors:
			b.Authors = []string{text}
		case FieldNarrators:
			b.Narrators = []string{text}
		case FieldSeries:
			series.Name = text
		case FieldPart:
			series.Part = text
		case FieldYear:
			b.Date = text
		case FieldASIN:
			b.ASIN = text
		case FieldLanguage:
			b.Language = text
		case FieldAbout:
			b.Description = text
		}
	}
	b.Series = []model.BookSeries{series}
	return b.Clean()
}

// Texts are the fields of a book as a form has them. Those of what the page
// showed tell whether something else is stored by now.
func Texts(b model.Book) map[BookField]string {
	out := map[BookField]string{FieldTitle: b.Title, FieldSubtitle: b.Subtitle, FieldPublisher: b.Publisher, FieldAuthors: joined(b.Authors), FieldNarrators: joined(b.Narrators), FieldYear: b.Date,
		FieldASIN: b.ASIN, FieldLanguage: b.Language, FieldAbout: b.Description, FieldSeries: "", FieldPart: ""}
	if len(b.Series) > 0 {
		out[FieldSeries], out[FieldPart] = b.Series[0].Name, b.Series[0].Part
	}
	return out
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
	if len(edits) == 0 {
		_, err := s.Arrival(folder)
		return err
	}
	_, err := s.save(folder, edits)
	return err
}

// save comes first in all the owner asks for: refused or not, what he typed
// is kept and the book is his, unless it is on its way out (ErrLate). The caller
// holds turn until the job is queued, so no other request changes the fields in
// between.
func (s *Service) save(folder string, edits Edits) (Arrival, error) {
	found, err := s.Arrival(folder)
	if err != nil {
		return found, err
	}
	if found.Storing || found.Open != 0 {
		if len(edits) == 0 {
			return found, nil // refused by who asks
		}
		return found, ErrLate
	}
	if err := s.begun(found.WaitingBook); err != nil || len(edits) == 0 {
		return found, err
	}
	err = s.in.Waiting.Change(folder, func(book *model.WaitingBook) error {
		redraft(book, edits.On(book.Wanted()))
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
