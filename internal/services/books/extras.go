package books

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/coverart"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The cover of either service, and the chapters of either service. The rest of an
// answer counts without them, and the browser never loads from there: the page
// shows Kontor's copy.
//
//	AskBook, AskRelease ─► offer, with chapters ──Take─► chosen: key of the m4b (build.go)
//	           └─────────► picture in the database ──Take─► draft.Cover: cover.jpg beside it

// Fields that are no text.
const (
	fieldCover    BookField = "cover"
	fieldChapters BookField = "chapters"
)

const (
	// chaptersOff is how far apart the lengths of the sound may be: more is
	// another edition, or an intro more, and the chapters begin elsewhere.
	chaptersOff = 2 * time.Second
	// mp3Padding is the silence an encoder adds to an mp3, at most about: its
	// length counts it, though players and the joining leave it out. In a book
	// of 105 files it came to 4 s.
	mp3Padding  = 60 * time.Millisecond
	maxChapters = 2000
	maxAddress  = 1000 // characters
)

// loadCover loads the picture at an address Audible names into the offer.
func (s *Service) loadCover(ctx context.Context, offer *model.BookOffer, address string) []repos.Cover {
	if address == "" {
		return nil
	}
	if len(address) > maxAddress {
		return keepCover(offer, nil, coverart.ErrPicture)
	}
	picture, err := s.in.Covers.Amazon(ctx, address)
	return keepCover(offer, picture, err)
}

// loadFront loads what the Cover Art Archive has for a release or its group
// into the offer. None is no failure.
func (s *Service) loadFront(ctx context.Context, offer *model.BookOffer, release, group string) []repos.Cover {
	picture, err := s.in.Covers.Front(ctx, release, group)
	if err == nil && picture == nil {
		return nil
	}
	return keepCover(offer, picture, err)
}

// keepCover notes the sum of a loaded picture in the offer, as one address may
// have another picture tomorrow, or why there is none.
func keepCover(offer *model.BookOffer, picture []byte, err error) []repos.Cover {
	var thumb []byte
	if err == nil {
		thumb = scan.Small(picture).Thumb
	}
	if err == nil && len(thumb) == 0 {
		err = coverart.ErrPicture // broken behind its head
	}
	if err != nil {
		offer.NoCover = string(reasonOf(err))
		return nil
	}
	sum := sha256.Sum256(picture)
	offer.Cover = hex.EncodeToString(sum[:])
	return []repos.Cover{{Sum: offer.Cover, Picture: picture, Thumb: thumb}}
}

func (s *Service) loadChapters(ctx context.Context, offer *model.BookOffer, shop string) {
	found, length, err := s.in.Audnexus.Chapters(ctx, offer.ASIN, shop)
	switch why := reasonOf(err); why {
	case "":
		offerChapters(offer, found, length)
	case reasonUnknown: // the book is there, so it has none
	default:
		offer.NoChapters = string(why)
	}
}

// offerChapters puts the chapters of the offer's service into it, or why not.
func offerChapters(offer *model.BookOffer, found []model.Chapter, length time.Duration) {
	if offer.Chapters = cleanChapters(found, length); offer.Chapters != nil {
		offer.Chapters.Service = offer.Service
		return
	}
	if len(found) > 0 {
		offer.NoChapters = string(reasonOdd)
	}
}

// cleanChapters keeps foreign chapters only if all can stand in an m4b: the
// first at 0, each after the one before.
func cleanChapters(found []model.Chapter, length time.Duration) *model.BookChapters {
	if len(found) == 0 || len(found) > maxChapters || found[0].Start != 0 {
		return nil
	}
	out := &model.BookChapters{Length: length}
	for i, chapter := range found {
		chapter.Title = line(chapter.Title)
		if chapter.Title == "" || i > 0 && chapter.Start <= found[i-1].Start {
			return nil
		}
		out.Chapters = append(out.Chapters, chapter)
	}
	return out
}

// chaptersFit says whether chapters are for the sound of the files.
func chaptersFit(book model.WaitingBook, chapters *model.BookChapters) bool {
	if !joins(book) || chapters == nil {
		return false
	}
	var padding time.Duration
	for _, file := range book.Files {
		if strings.EqualFold(path.Ext(file.Name), ".mp3") {
			padding += mp3Padding
		}
	}
	more := chapters.Length - book.Length
	return more <= chaptersOff && more >= -chaptersOff-padding &&
		chapters.Chapters[len(chapters.Chapters)-1].Start < book.Length
}

// Extra is a cover or chapters to choose. Preset says those of the service are marked.
type Extra struct{ Preset bool }

// CoverChoice is the cover to choose, or nil. The offer's is marked if the
// book has none, or one of the same service already.
func (a Arrival) CoverChoice() *Extra {
	if a.Offer == nil || a.Offer.Cover == "" {
		return nil
	}
	mine := a.Wanted()
	if mine.Cover != "" {
		return &Extra{Preset: a.KeptCover() == ""}
	}
	refused := a.Taken != nil && slices.Contains(strings.Fields(a.Taken.Cover), a.Offer.Cover)
	return &Extra{Preset: a.CoverFrom == "" && !refused}
}

// KeptCover is the sum of a cover taken from another service than the offer's,
// or "". The page offers to keep it, and marks that.
func (a Arrival) KeptCover() string {
	if a.Offer == nil {
		return ""
	}
	mine := a.Wanted()
	if mine.Cover == a.Offer.Cover || mine.CoverBy == a.Offer.Service {
		return ""
	}
	return mine.Cover
}

// ChapterChoice are the chapters to choose, or nil. Its own are marked,
// unless the owner took some before: those of the same service are marked
// then, else what was taken, if it still fits (KeptChapters).
func (a Arrival) ChapterChoice() *Extra {
	if a.Offer == nil || !chaptersFit(a.WaitingBook, a.Offer.Chapters) {
		return nil
	}
	return &Extra{Preset: a.Chosen != nil && a.Chosen.Service == a.Offer.Service}
}

// KeptChapters are those taken from another service than the offer's that fit
// the files, or nil. The page offers to keep them, in the place of the files' own.
func (a Arrival) KeptChapters() *model.BookChapters {
	if a.Offer == nil || a.Chosen == nil || a.Chosen.Service == a.Offer.Service || !chaptersFit(a.WaitingBook, a.Chosen) {
		return nil
	}
	return a.Chosen
}

// Source is where a field, the cover or the chapters come from.
type Source string

const (
	sourceOwn         Source = "" // the files, or what the owner entered
	sourceAudible     Source = "audible"
	sourceMusicBrainz Source = "musicbrainz"
	sourceKept        Source = "kept" // Arrival.KeptCover, Arrival.KeptChapters
)

// sourceOf is what the page marks to take from an offer of a service.
func sourceOf(service model.BookService) Source {
	if service == model.FromMusicBrainz {
		return sourceMusicBrainz
	}
	return sourceAudible
}

// Source is the value of the offer's side of a choice.
func (a Arrival) Source() Source {
	if a.Offer == nil {
		return sourceOwn
	}
	return sourceOf(a.Offer.Service)
}

// Picks are what the owner chose of an offer. A cover or chapters the page did
// not offer are not named: they stay.
type Picks struct {
	ID      string // BookOffer.Key of the offer, at its Service
	Service model.BookService
	Seen    string // Arrival.Seen of the page, always needed
	From    map[BookField]Source
	// Newer says of a field as stored that the page showed another.
	Newer func(field BookField, stored string) bool
}

// newer asks for the part with the series: they are chosen together.
func (p Picks) newer(name BookField, stored map[BookField]string) bool {
	return p.Newer(name, stored[name]) || name == FieldSeries && p.Newer(FieldPart, stored[FieldPart])
}

// ErrSeen means the offer, the cover or the chapters are not those the page
// showed.
var ErrSeen = errors.New("another offer, cover or chapters than the page showed")

// Seen is a short hash of the offer, the cover and the chapters the page shows,
// chosen ones too: files and other windows change them.
func (a Arrival) Seen() string {
	data, _ := json.Marshal([]any{a.Offer, a.CoverFrom, a.Color, a.BookEntry.Chapters, a.BookEntry.Length, a.Wanted().Cover, a.Chosen}) // plain values
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// Take keeps the edits and puts fields of an offer into the draft. A field
// edited on the same page stays: what the owner writes goes before what was
// marked. So does one stored since the page was opened; those are returned.
func (s *Service) Take(folder string, edits Edits, picks Picks) (newer []BookField, err error) {
	err = s.settle(folder, edits, func(book *model.WaitingBook) error {
		if book.Offer == nil {
			return ErrSettled
		}
		if book.Offer.Service != picks.Service || book.Offer.Key() != picks.ID {
			return ErrOffer
		}
		if picks.Seen != seen(*book) {
			return ErrSeen
		}
		draft, offer, theirs := book.Wanted(), book.Offer.Book, sourceOf(book.Offer.Service)
		stored := Texts(draft)
		for _, f := range dataFields {
			switch {
			case picks.From[f.name] != theirs || edits.has(f.name) || f.text(offer) == "" || f.same(draft, offer):
			case picks.newer(f.name, stored):
				newer = append(newer, f.name)
			default:
				f.take(&draft, offer)
			}
		}
		chosen := picks.extras(*book, &draft)
		redraft(book, draft)
		rechapter(book, chosen)
		book.Taken, book.Offer = lastTaken(*book), nil
		return nil
	})
	return newer, err
}

// lastTaken is what counts as taken from a service from now on. What the offer
// leaves empty stays as taken before: else it would count as typed by the owner.
// Its Cover lists the sums of all covers seen, "a1… 9f…": one not on the book
// now was refused, whichever service offered another since.
func lastTaken(book model.WaitingBook) *model.Book {
	out := book.Offer.Book
	if book.Taken == nil {
		return &out
	}
	for _, f := range dataFields {
		if f.text(out) == "" {
			f.take(&out, *book.Taken)
		}
	}
	covers := strings.Fields(book.Taken.Cover)
	if out.Cover != "" && !slices.Contains(covers, out.Cover) {
		covers = append(covers, out.Cover)
	}
	out.Cover = strings.Join(covers, " ")
	return &out
}

// extras puts the picked cover into the draft and returns the chapters picked.
func (p Picks) extras(book model.WaitingBook, draft *model.Book) *model.BookChapters {
	now, chosen := Arrival{WaitingBook: book, Joins: joins(book)}, book.Chosen
	cover, coverPicked := p.From[fieldCover]
	chapters, chaptersPicked := p.From[fieldChapters]
	theirs := sourceOf(book.Offer.Service)
	if coverPicked && cover != sourceKept && now.CoverChoice() != nil {
		draft.Cover, draft.CoverBy = "", ""
		if cover == theirs {
			draft.Cover, draft.CoverBy = book.Offer.Cover, book.Offer.Service
		}
	}
	if chaptersPicked && chapters != sourceKept && now.ChapterChoice() != nil {
		chosen = nil
		if chapters == theirs {
			chosen = book.Offer.Chapters
		}
	}
	return chosen
}

// seen is Arrival.Seen of a book as it is stored now.
func seen(book model.WaitingBook) string { return Arrival{WaitingBook: book}.Seen() }

// TakeOwn gives a book the cover or the chapters of its files back, if the page
// showed those it has now (Arrival.Seen). Nothing is left to do the second time.
func (s *Service) TakeOwn(folder string, edits Edits, shown string, what BookField) error {
	return s.settle(folder, edits, func(book *model.WaitingBook) error {
		own := what == fieldCover && book.Wanted().Cover == "" || what == fieldChapters && book.Chosen == nil
		if !own && shown != seen(*book) {
			return ErrSeen
		}
		switch what {
		case fieldCover:
			draft := book.Wanted()
			draft.Cover, draft.CoverBy = "", ""
			redraft(book, draft)
		case fieldChapters:
			rechapter(book, nil)
		}
		return nil
	})
}

// settle keeps the edits and changes the book, if nothing works on it.
func (s *Service) settle(folder string, edits Edits, change func(*model.WaitingBook) error) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	found, err := s.save(folder, edits)
	if err == nil {
		err = found.free()
	}
	if err != nil {
		return err
	}
	return s.in.Waiting.Change(folder, change)
}

// rechapter gives a book other chapters, nil for its own: another m4b.
func rechapter(book *model.WaitingBook, chosen *model.BookChapters) {
	if !reflect.DeepEqual(book.Chosen, chosen) {
		book.Chosen, book.Plan = chosen, 0
	}
}

// OfferedCover returns the small copy of a cover of a service Kontor keeps for a
// book, by the sum of the picture; empty if there is none.
func (s *Service) OfferedCover(folder, sum string) ([]byte, error) {
	if s.in == nil {
		return nil, ErrNoBook
	}
	_, thumb, err := s.in.Waiting.Cover(folder, sum)
	return thumb, err
}
