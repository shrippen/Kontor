package books

import (
	"context"
	"slices"
	"time"

	"kontor/internal/drivers/audible"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// The cover and the chapters of Audible. The rest of an answer counts without
// them, and the browser never loads from there: the page shows Kontor's copy.
//
//	AskBook ─► offer, with chapters ──Take─► chosen: key of the m4b (build.go)
//	    └────► picture in the database ──Take─► draft.Cover: cover.jpg beside it

// Fields that are no text.
const (
	FieldCover    BookField = "cover"
	FieldChapters BookField = "chapters"
)

const (
	// chaptersOff is how far apart the lengths of the sound may be: more is
	// another edition, or an intro more, and the chapters begin elsewhere.
	chaptersOff = 2 * time.Second
	maxChapters = 2000
	maxAddress  = 1000 // characters
)

// loadCover notes the address in the offer once the picture is there.
func (s *Service) loadCover(ctx context.Context, offer *model.BookOffer, address string) (picture, thumb []byte) {
	if address == "" {
		return nil, nil
	}
	err := error(audible.ErrPicture)
	if len(address) <= maxAddress {
		picture, err = s.in.Audible.Cover(ctx, address)
	}
	if err == nil {
		thumb = scan.Small(picture).Thumb
	}
	if err == nil && len(thumb) == 0 {
		err = audible.ErrPicture // broken behind its head
	}
	if err != nil {
		offer.NoCover = string(reasonOf(err))
		return nil, nil
	}
	offer.Cover = address
	return picture, thumb
}

func (s *Service) loadChapters(ctx context.Context, offer *model.BookOffer, shop string) {
	found, length, err := s.in.Audnexus.Chapters(ctx, offer.ASIN, shop)
	switch why := reasonOf(err); why {
	case "":
		offer.Chapters = cleanChapters(found, length)
	case reasonUnknown: // the book is there, so it has none
	default:
		offer.NoChapters = string(why)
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
	return joins(book) && chapters != nil && (chapters.Length-book.Length).Abs() <= chaptersOff &&
		chapters.Chapters[len(chapters.Chapters)-1].Start < book.Length
}

// Extra is a cover or chapters to choose. Preset says Audible's are marked.
type Extra struct{ Preset bool }

// CoverChoice is the cover to choose, or nil. Audible's is marked if the book
// has none, or one of Audible already.
func (a Arrival) CoverChoice() *Extra {
	if a.Offer == nil || a.Offer.Cover == "" {
		return nil
	}
	refused := a.Taken != nil && a.Taken.Cover == a.Offer.Cover
	return &Extra{Preset: a.Wanted().Cover != "" || a.CoverFrom == "" && !refused}
}

// ChapterChoice are the chapters to choose, or nil. Its own are marked,
// unless the owner took Audible's before.
func (a Arrival) ChapterChoice() *Extra {
	if a.Offer == nil || !chaptersFit(a.WaitingBook, a.Offer.Chapters) {
		return nil
	}
	return &Extra{Preset: a.Chosen != nil}
}

// Take puts fields of the offer with this ASIN into the draft, the others as
// the owner has them. One changed on the page in the same go stays: what the
// owner writes goes before what was marked.
func (s *Service) Take(folder string, draft model.Book, asin string, fields []BookField) error {
	found, err := s.free(folder)
	switch {
	case err != nil:
		return err
	case found.Asking:
		return ErrNotNow
	case found.Offer == nil || found.Offer.ASIN != asin:
		return ErrOffer
	}
	mine, offer := found.Wanted(), found.Offer.Book
	for _, f := range dataFields {
		if slices.Contains(fields, f.name) && f.same(mine, draft) && f.text(offer) != "" {
			f.take(&draft, offer)
		}
	}

	// Without a choice on the page these stay as they are.
	if found.CoverChoice() != nil {
		draft.Cover = ""
		if slices.Contains(fields, FieldCover) {
			draft.Cover = offer.Cover
		}
	}
	chosen := found.Chosen
	if found.ChapterChoice() != nil {
		chosen = nil
		if slices.Contains(fields, FieldChapters) {
			chosen = found.Offer.Chapters
		}
	}
	done, err := s.in.Waiting.Take(folder, draft, asin, chosen)
	if err == nil && !done {
		err = ErrOffer
	}
	return err
}

// TakeOwn gives a book the cover or the chapters of its files back.
func (s *Service) TakeOwn(folder string, draft model.Book, what BookField) error {
	if _, err := s.free(folder); err != nil {
		return err
	}
	if what == FieldCover {
		draft.Cover = ""
	}
	if err := s.in.Waiting.SetDraft(folder, draft); err != nil || what != FieldChapters {
		return err
	}
	return s.in.Waiting.OwnChapters(folder)
}

// OfferedCover returns the small copy of a cover of Audible Kontor keeps for a
// book; empty if there is none from this address.
func (s *Service) OfferedCover(folder, address string) ([]byte, error) {
	if s.in == nil {
		return nil, ErrNoBook
	}
	_, thumb, err := s.in.Waiting.Cover(folder, address)
	return thumb, err
}
