package books

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// What Audible knows of a book (G-03). Each step is a click of the owner:
//
//	author, title ─AskSearch─► hits ─AskBook(ASIN)─► offer ─Take─► draft
//
// Nothing here touches a file, and whatever fails, the fields stay to be
// filled in by hand.

// askAudible is a job that asks about one book.
const askAudible jobs.Kind = "audible"

const (
	maxLine = 500   // characters of a title or name
	maxText = 20000 // of a description
	maxList = 50    // people, or hits
)

var (
	// ErrOffer means the page showed what Audible said before, or of another book.
	ErrOffer = errors.New("not the newest answer about this book")
	// ErrNoWords means there is neither author nor title to search for.
	ErrNoWords = errors.New("neither author nor title to search for")
	// ErrASIN means the text is not the number of a book at Audible.
	ErrASIN = errors.New("not an ASIN: ten letters and digits")
)

// Audible finds books by author and title (drivers/audible).
type Audible interface {
	Search(ctx context.Context, author, title, shop string) ([]model.Book, error)
}

// Audnexus tells all of one book (drivers/audnexus).
type Audnexus interface {
	Book(ctx context.Context, asin, shop string) (model.Book, error)
}

// Reason is why Audible was asked in vain; the page has a text for each.
type Reason string

const (
	reasonBusy    Reason = "busy"
	reasonAnswer  Reason = "answer"  // it has another form than it used to
	reasonUnknown Reason = "unknown" // no such ASIN in this country
	reasonAway    Reason = "away"    // not reached, or out of order
)

func reasonOf(err error) Reason {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, audible.ErrBusy), errors.Is(err, audnexus.ErrBusy):
		return reasonBusy
	case errors.Is(err, audible.ErrAnswer), errors.Is(err, audnexus.ErrAnswer):
		return reasonAnswer
	case errors.Is(err, audnexus.ErrUnknown):
		return reasonUnknown
	}
	return reasonAway
}

// AskSearch keeps the fields as the owner has them and queues a search for
// their author and title.
func (s *Service) AskSearch(folder string, draft model.Book) error {
	var author string
	if len(draft.Authors) > 0 {
		author = draft.Authors[0]
	}
	var wrong error
	if author == "" && draft.Title == "" {
		wrong = ErrNoWords
	}
	return s.ask(folder, draft, wrong, func(ctx context.Context, shop string) error {
		found, err := s.in.Audible.Search(ctx, author, draft.Title, shop)
		if err != nil {
			return err
		}
		search := model.BookSearch{Author: author, Title: draft.Title}
		for _, hit := range found[:min(len(found), maxList)] {
			// One without a right number cannot be chosen.
			if hit = cleanBook(hit); draftASIN.MatchString(hit.ASIN) {
				search.Books = append(search.Books, hit)
			}
		}
		return s.in.Waiting.SetSearch(folder, search)
	})
}

// AskBook keeps the fields as the owner has them and queues reading what
// Audible says of the book with this ASIN.
func (s *Service) AskBook(folder string, draft model.Book, asin string) error {
	var wrong error
	if !draftASIN.MatchString(asin) {
		wrong = ErrASIN
	}
	return s.ask(folder, draft, wrong, func(ctx context.Context, shop string) error {
		found, err := s.in.Audnexus.Book(ctx, asin, shop)
		if err != nil {
			return err
		}
		if found = cleanBook(found); found.ASIN != asin || found.Title == "" {
			return fmt.Errorf("%w: asked for %s, got %q %q", audnexus.ErrAnswer, asin, found.ASIN, found.Title)
		}
		return s.in.Waiting.SetOffer(folder, found)
	})
}

// ask keeps the fields even if what is asked for is wrong: they were typed.
func (s *Service) ask(folder string, draft model.Book, wrong error, run func(ctx context.Context, shop string) error) error {
	found, err := s.free(folder)
	switch {
	case err != nil:
		return err
	case !found.Asks:
		return ErrReadOnly
	case found.Asking:
		return ErrNotNow
	}
	if !sameBook(found.Wanted(), draft) {
		if err := s.in.Waiting.SetDraft(folder, draft); err != nil {
			return err
		}
	}
	if wrong != nil {
		return wrong
	}
	shop := s.shelves[found.Library].Shop
	return s.in.Asks.Add(jobs.Job{Kind: askAudible, Key: folder, Run: func(ctx context.Context) error {
		err := run(ctx, shop)
		if errors.Is(err, repos.ErrNoBook) {
			return nil // the book left the inbox meanwhile
		}
		return err
	}})
}

// BookField is a field the owner can take from Audible.
type BookField string

// field is how one is read and copied. Values are compared as text.
type field struct {
	name BookField
	text func(model.Book) string
	take func(to *model.Book, from model.Book)
}

var dataFields = []field{
	{"title", func(b model.Book) string { return b.Title }, func(to *model.Book, from model.Book) { to.Title = from.Title }},
	{"authors", func(b model.Book) string { return joined(b.Authors) }, func(to *model.Book, from model.Book) { to.Authors = from.Authors }},
	{"narrators", func(b model.Book) string { return joined(b.Narrators) }, func(to *model.Book, from model.Book) { to.Narrators = from.Narrators }},
	{"series", seriesOf, func(to *model.Book, from model.Book) { to.Series = from.Series }},
	{"year", func(b model.Book) string { return b.Date }, func(to *model.Book, from model.Book) { to.Date = from.Date }},
	{"asin", func(b model.Book) string { return b.ASIN }, func(to *model.Book, from model.Book) { to.ASIN = from.ASIN }},
	{"language", func(b model.Book) string { return b.Language }, func(to *model.Book, from model.Book) { to.Language = from.Language }},
	{"about", func(b model.Book) string { return b.Description }, func(to *model.Book, from model.Book) { to.Description = from.Description }},
}

func joined(people []string) string { return strings.Join(people, model.PeopleSep) }

// seriesOf writes the main series, "Weather · 2.5"; the only one a book keeps.
func seriesOf(b model.Book) string {
	if len(b.Series) == 0 {
		return ""
	}
	if b.Series[0].Part == "" {
		return b.Series[0].Name
	}
	return b.Series[0].Name + " · " + b.Series[0].Part
}

// same compares a field but for the blanks, which a form does not keep.
func (f field) same(a, b model.Book) bool {
	return slices.Equal(strings.Fields(f.text(a)), strings.Fields(f.text(b)))
}

// sameBook compares all fields, to the blank.
func sameBook(a, b model.Book) bool {
	return !slices.ContainsFunc(dataFields, func(f field) bool { return f.text(a) != f.text(b) })
}

// Choice is a field Audible has otherwise. Preset says that its value is
// marked: not where the owner has changed the field by hand.
type Choice struct {
	Field        BookField
	Mine, Theirs string
	Preset       bool
}

// Choices are the fields to choose, once Audible told of a book.
func (a Arrival) Choices() []Choice {
	if a.Offer == nil {
		return nil
	}
	var out []Choice
	mine := a.Wanted()
	for _, f := range dataFields {
		if f.text(*a.Offer) == "" || f.same(mine, *a.Offer) {
			continue
		}
		byHand := !f.same(mine, a.Book) && (a.Taken == nil || !f.same(mine, *a.Taken))
		out = append(out, Choice{Field: f.name, Mine: f.text(mine), Theirs: f.text(*a.Offer), Preset: !byHand})
	}
	return out
}

// Take puts fields of the offer with this ASIN into the draft, the others as
// the owner has them. One changed on the page in the same go stays: what the
// owner writes goes before what was marked.
func (s *Service) Take(folder string, draft model.Book, asin string, fields []BookField) error {
	found, err := s.free(folder)
	if err != nil {
		return err
	}
	if found.Offer == nil || found.Offer.ASIN != asin {
		return ErrOffer
	}
	mine := found.Wanted()
	for _, f := range dataFields {
		if slices.Contains(fields, f.name) && f.same(mine, draft) && f.text(*found.Offer) != "" {
			f.take(&draft, *found.Offer)
		}
	}
	done, err := s.in.Waiting.Take(folder, draft, asin)
	if err == nil && !done {
		err = ErrOffer
	}
	return err
}

var paragraphs = regexp.MustCompile(`\n{3,}`)

// cleanBook keeps of a foreign book what a waiting one has fields for, each in
// the form and length these take.
func cleanBook(b model.Book) model.Book {
	out := model.Book{ASIN: strings.ToUpper(line(b.ASIN)), Title: line(b.Title), Subtitle: line(b.Subtitle), Authors: people(b.Authors),
		Narrators: people(b.Narrators), Language: line(b.Language), Length: max(b.Length, 0)}
	if len(b.Date) >= len("2006") && draftYear.MatchString(b.Date[:len("2006")]) {
		out.Date = b.Date[:len("2006")]
	}
	if len(b.Series) > 0 && line(b.Series[0].Name) != "" {
		out.Series = []model.BookSeries{{Name: line(b.Series[0].Name), Part: line(b.Series[0].Part)}}
	}

	var lines []string
	for text := range strings.SplitSeq(cut(b.Description, maxText), "\n") {
		lines = append(lines, strings.Join(strings.FieldsFunc(text, blank), " "))
	}
	out.Description = strings.TrimSpace(paragraphs.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
	return out
}

func people(names []string) []string {
	var out []string
	for _, name := range names[:min(len(names), maxList)] {
		// The semicolon parts people in a field and in the tags.
		if name = line(strings.ReplaceAll(name, ";", ",")); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// line is a text without line breaks and signs nobody sees.
func line(text string) string {
	return cut(strings.Join(strings.FieldsFunc(strings.ToValidUTF8(text, ""), blank), " "), maxLine)
}

// blank is what words are parted by: spaces, and with them control signs and
// those that turn the direction of the text around them.
func blank(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

func cut(text string, most int) string {
	runes := []rune(strings.ToValidUTF8(text, ""))
	return string(runes[:min(len(runes), most)])
}
