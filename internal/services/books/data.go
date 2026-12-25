package books

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// What Audible and MusicBrainz know of a book (G-03). Each step is a click of
// the owner:
//
//	author, title ─AskSearch, AskReleaseSearch─► hits
//	ASIN, release ─AskBook, AskRelease─────────► offer ─Take─► draft
//
// Nothing here touches a file, and whatever fails, the fields stay to be
// filled in by hand.

// Jobs that ask about one book, one kind for each service: the page names it.
const (
	askAudible     jobs.Kind = "audible"
	askMusicBrainz jobs.Kind = "musicbrainz"
)

// askKind is the kind of the jobs that ask a service.
func askKind(service model.BookService) jobs.Kind {
	if service == model.FromMusicBrainz {
		return askMusicBrainz
	}
	return askAudible
}

const (
	maxLine = 500   // characters of a title or name
	maxText = 20000 // of a description
	maxList = 50    // people, or hits
)

var (
	// ErrOffer means the page showed what Audible said before, or of another book.
	ErrOffer = errors.New("not the newest answer about this book")
	// ErrSettled means there is none any more: taken, or asked anew.
	ErrSettled = fmt.Errorf("%w: there is none", ErrOffer)
	// ErrNoWords means there is neither author nor title to search for.
	ErrNoWords = errors.New("neither author nor title to search for")
	errOwn     = errors.New("the answer could not be kept")
	// ErrASIN means the text is not the number of a book at Audible.
	ErrASIN = errors.New("not an ASIN: ten letters and digits")
)

// Audible finds books by author and title (drivers/audible).
type Audible interface {
	Search(ctx context.Context, author, title, shop string) ([]model.Book, error)
}

// Covers loads covers (drivers/coverart).
type Covers interface {
	Amazon(ctx context.Context, address string) ([]byte, error)
	Front(ctx context.Context, release, group string) ([]byte, error)
}

// Audnexus tells all of one book, and its chapters (drivers/audnexus).
type Audnexus interface {
	Book(ctx context.Context, asin, shop string) (model.Book, error)
	Chapters(ctx context.Context, asin, shop string) ([]model.Chapter, time.Duration, error)
}

// MusicBrainz finds releases of books, and reads one (drivers/musicbrainz).
type MusicBrainz interface {
	SearchBooks(ctx context.Context, author, title string) ([]model.BookHit, error)
	Book(ctx context.Context, id string) (model.Book, model.BookChapters, string, error)
}

// Reason is why a service was asked in vain; the page has a text for each.
type Reason string

const (
	reasonBusy    Reason = "busy"
	reasonAnswer  Reason = "answer"  // it has another form than it used to
	reasonUnknown Reason = "unknown" // no such ASIN in this country, or no such release
	reasonOwn     Reason = "own"     // the answer came, but Kontor could not keep it
	reasonPicture Reason = "picture" // the cover is none
	reasonOdd     Reason = "odd"     // chapters no m4b can have
	reasonAway    Reason = "away"    // not reached, or out of order
)

func reasonOf(err error) Reason {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, audible.ErrBusy), errors.Is(err, audnexus.ErrBusy), errors.Is(err, coverart.ErrBusy):
		return reasonBusy
	case errors.Is(err, audible.ErrAnswer), errors.Is(err, audnexus.ErrAnswer), errors.Is(err, musicbrainz.ErrAnswer):
		return reasonAnswer
	case errors.Is(err, audnexus.ErrUnknown), errors.Is(err, musicbrainz.ErrNotFound):
		return reasonUnknown
	case errors.Is(err, coverart.ErrPicture):
		return reasonPicture
	case errors.Is(err, errOwn):
		return reasonOwn
	}
	return reasonAway
}

// AskSearch keeps the edits and queues a search at Audible for the author and
// title.
func (s *Service) AskSearch(folder string, edits Edits) error {
	return s.search(folder, edits, model.FromAudible, func(ctx context.Context, author, title, shop string) ([]model.BookHit, error) {
		found, err := s.in.Audible.Search(ctx, author, title, shop)
		var hits []model.BookHit
		for _, book := range found {
			// One without a right number cannot be chosen.
			if draftASIN.MatchString(cleanBook(book).ASIN) {
				hits = append(hits, model.BookHit{Book: book})
			}
		}
		return hits, err
	})
}

// AskReleaseSearch is AskSearch at MusicBrainz, which knows no countries.
func (s *Service) AskReleaseSearch(folder string, edits Edits) error {
	return s.search(folder, edits, model.FromMusicBrainz, func(ctx context.Context, author, title, _ string) ([]model.BookHit, error) {
		found, err := s.in.MusicBrainz.SearchBooks(ctx, author, title)
		var hits []model.BookHit
		for _, hit := range found {
			if id, ok := musicbrainz.ReleaseID(hit.ID); ok {
				hit.ID, hit.Country, hit.Format = id, line(hit.Country), line(hit.Format)
				hits = append(hits, hit)
			}
		}
		return hits, err
	})
}

// finder searches a service; its hits can all be chosen.
type finder func(ctx context.Context, author, title, shop string) ([]model.BookHit, error)

func (s *Service) search(folder string, edits Edits, service model.BookService, find finder) error {
	return s.ask(folder, edits, service, func(now Arrival) (question, error) {
		book := now.Wanted()
		var author string
		if len(book.Authors) > 0 {
			author = book.Authors[0]
		}
		if author == "" && book.Title == "" {
			return nil, ErrNoWords
		}
		return func(ctx context.Context, shop string) (answer, error) {
			found, err := find(ctx, author, book.Title, shop)
			search := &model.BookSearch{Service: service, Author: author, Title: book.Title}
			for _, hit := range found[:min(len(found), maxList)] {
				hit.Book = cleanBook(hit.Book)
				search.Books = append(search.Books, hit)
			}
			return answer{note: func(book *model.WaitingBook) { book.Search, book.Offer = search, nil }}, err
		}, nil
	})
}

// AskBook keeps the edits and queues reading what Audible says of the book
// with this ASIN; "" is the one in the fields.
func (s *Service) AskBook(folder string, edits Edits, asin string) error {
	return s.ask(folder, edits, model.FromAudible, func(now Arrival) (question, error) {
		asin := cmp.Or(asin, now.Wanted().ASIN)
		if !draftASIN.MatchString(asin) {
			return nil, ErrASIN
		}
		return func(ctx context.Context, shop string) (answer, error) {
			found, err := s.in.Audnexus.Book(ctx, asin, shop)
			if err != nil {
				return answer{}, err
			}
			address := found.Cover
			if found = cleanBook(found); found.ASIN != asin || found.Title == "" {
				return answer{}, fmt.Errorf("%w: asked for %s, got %q %q", audnexus.ErrAnswer, asin, found.ASIN, found.Title)
			}
			offer := &model.BookOffer{Book: found}
			covers := s.loadCover(ctx, offer, address)
			if now.Joins { // a finished m4b keeps those it has
				s.loadChapters(ctx, offer, shop)
			}
			// Cut short, what is missing did not fail.
			return answer{func(book *model.WaitingBook) { book.Offer = offer }, covers}, ctx.Err()
		}, nil
	})
}

// AskRelease keeps the edits and queues reading what MusicBrainz says of the
// release with this ID, with the cover the Cover Art Archive has for it. It
// has no ASIN or description to offer.
func (s *Service) AskRelease(folder string, edits Edits, release string) error {
	return s.ask(folder, edits, model.FromMusicBrainz, func(now Arrival) (question, error) {
		id, ok := musicbrainz.ReleaseID(release)
		if !ok {
			return nil, ErrOffer // no page shows such a hit
		}
		return func(ctx context.Context, _ string) (answer, error) {
			found, chapters, group, err := s.in.MusicBrainz.Book(ctx, id)
			if err != nil {
				return answer{}, err
			}
			if found = cleanBook(found); found.Title == "" {
				return answer{}, fmt.Errorf("%w: release %s without a title", musicbrainz.ErrAnswer, id)
			}
			offer := &model.BookOffer{Book: found, Service: model.FromMusicBrainz, ID: id}
			if now.Joins {
				offerChapters(offer, chapters.Chapters, chapters.Length)
			}
			covers := s.loadFront(ctx, offer, id, group)
			// Cut short, what is missing did not fail.
			return answer{func(book *model.WaitingBook) { book.Offer = offer }, covers}, ctx.Err()
		}, nil
	})
}

// question asks a shop.
type question func(ctx context.Context, shop string) (answer, error)

// answer notes with the book what came of it, and has the covers to keep.
type answer struct {
	note   func(*model.WaitingBook)
	covers []repos.Cover
}

// ask queues the question for a service that about makes of the fields.
func (s *Service) ask(folder string, edits Edits, service model.BookService, about func(Arrival) (question, error)) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	found, err := s.save(folder, edits)
	if err == nil {
		err = found.free()
	}
	switch {
	case err != nil:
		return err
	case !found.Asks:
		return ErrReadOnly
	case found.Asking:
		return ErrNotNow
	}
	put, err := about(found)
	if err != nil {
		return err
	}

	shop := s.shelves[found.Library].Shop
	s.in.asking(folder, service)
	return s.in.Asks.Add(jobs.Job{Kind: askKind(service), Key: folder, Run: func(ctx context.Context) error {
		got, err := put(ctx, shop)
		if err != nil {
			return err
		}
		err = s.in.Waiting.Change(folder, func(book *model.WaitingBook) error { got.note(book); return nil }, got.covers...)
		if errors.Is(err, repos.ErrNoBook) {
			return nil // the book left the inbox meanwhile
		}
		if err != nil {
			return fmt.Errorf("%w: %w", errOwn, err)
		}
		return nil
	}})
}

// BookField is a field the owner can take from a service.
type BookField string

// field is how one is read and copied. Values are compared as text.
type field struct {
	name BookField
	text func(model.Book) string
	take func(to *model.Book, from model.Book)
}

var dataFields = []field{
	{FieldTitle, func(b model.Book) string { return b.Title }, func(to *model.Book, from model.Book) { to.Title = from.Title }},
	{FieldAuthors, func(b model.Book) string { return joined(b.Authors) }, func(to *model.Book, from model.Book) { to.Authors = from.Authors }},
	{FieldNarrators, func(b model.Book) string { return joined(b.Narrators) }, func(to *model.Book, from model.Book) { to.Narrators = from.Narrators }},
	{FieldSeries, seriesOf, func(to *model.Book, from model.Book) { to.Series = from.Series }},
	{FieldYear, func(b model.Book) string { return b.Date }, func(to *model.Book, from model.Book) { to.Date = from.Date }},
	{FieldASIN, func(b model.Book) string { return b.ASIN }, func(to *model.Book, from model.Book) { to.ASIN = from.ASIN }},
	{FieldLanguage, func(b model.Book) string { return b.Language }, func(to *model.Book, from model.Book) { to.Language = from.Language }},
	{FieldAbout, func(b model.Book) string { return b.Description }, func(to *model.Book, from model.Book) { to.Description = from.Description }},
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

// same compares a field of two books in their clean form.
func (f field) same(a, b model.Book) bool { return f.text(a) == f.text(b) }

// Choice is a field the service has otherwise. Preset says that its value is
// marked: not where the owner has changed the field by hand.
type Choice struct {
	Field        BookField
	Mine, Theirs string
	Preset       bool
}

// Choices are the fields to choose, once a service told of a book.
func (a Arrival) Choices() []Choice {
	if a.Offer == nil {
		return nil
	}
	var out []Choice
	mine, files := a.Wanted(), a.Book.Clean()
	for _, f := range dataFields {
		if f.text(a.Offer.Book) == "" || f.same(mine, a.Offer.Book) {
			continue
		}
		byHand := !f.same(mine, files) && (a.Taken == nil || !f.same(mine, *a.Taken))
		out = append(out, Choice{Field: f.name, Mine: f.text(mine), Theirs: f.text(a.Offer.Book), Preset: !byHand})
	}
	return out
}

var paragraphs = regexp.MustCompile(`\n{3,}`)

// cleanBook keeps of a foreign book what a waiting one has fields for, each in
// the form and length these take.
func cleanBook(b model.Book) model.Book {
	out := model.Book{ASIN: line(b.ASIN), Title: line(b.Title), Subtitle: line(b.Subtitle), Authors: people(b.Authors),
		Narrators: people(b.Narrators), Language: line(b.Language), Date: b.Date, Length: max(b.Length, 0)}
	if len(b.Series) > 0 && line(b.Series[0].Name) != "" {
		out.Series = []model.BookSeries{{Name: line(b.Series[0].Name), Part: line(b.Series[0].Part)}}
	}

	var lines []string
	for text := range strings.SplitSeq(cut(visible(b.Description), maxText), "\n") {
		lines = append(lines, strings.Join(strings.Fields(text), " "))
	}
	out.Description = paragraphs.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	if out = out.Clean(); !draftYear.MatchString(out.Date) {
		out.Date = ""
	}
	return out
}

func people(names []string) []string {
	var out []string
	for _, name := range names[:min(len(names), maxList)] {
		// The semicolon parts people in a field and in the tags.
		out = append(out, line(strings.ReplaceAll(name, ";", ",")))
	}
	return out
}

// line is a text of bearable length without signs nobody sees.
func line(text string) string { return cut(strings.TrimSpace(visible(text)), maxLine) }

// blank is what words are parted by: spaces, and control signs with them.
func blank(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// The joiners show nothing themselves, but Persian and Hindi words and many an
// emoji are written with them.
const (
	nonJoiner  = '\u200c'
	wordJoiner = '\u200d'
)

// visible drops the format signs (Cf): zero-width spaces, soft hyphens, marks
// of direction. They make two titles that look alike differ. The Arabic
// number signs are of the same kind but are seen.
func visible(text string) string {
	seen := false
	out := strings.Map(func(r rune) rune {
		joins := r == nonJoiner || r == wordJoiner
		if unicode.Is(unicode.Cf, r) && !joins && !unicode.Is(unicode.Prepended_Concatenation_Mark, r) {
			return -1
		}
		seen = seen || !joins && !blank(r)
		return r
	}, strings.ToValidUTF8(text, ""))
	if !seen {
		return ""
	}
	return out
}

func cut(text string, most int) string {
	runes := []rune(text)
	return string(runes[:min(len(runes), most)])
}
