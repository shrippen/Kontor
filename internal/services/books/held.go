package books

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// round is what sure depends on besides the book itself, read once for all of them.
type round struct {
	s       *Service
	now     time.Time
	waiting []model.WaitingBook
	tried   map[string]model.ChangeState // by folder: what lay there came in before
	have    map[string]int               // the books of libraries and inbox, by twinKeys
	shut    string                       // libraries with folders that cannot be read
	unread  string                       // libraries the catalogue may lack books of, and why
	care    string                       // books that cannot be read just now
	unclear []unclear                    // books of which the catalogue does not know enough
	askFrom time.Time                    // Audible is left alone until then
	stop    model.BookTry                // nothing is taken in until its Stop
}

func (s *Service) newRound(now time.Time) (round, error) {
	out := round{s: s, now: now, have: map[string]int{}}
	var err error
	if out.waiting, err = s.in.Waiting.All(); err != nil {
		return out, err
	}
	out.stop = stopOf(out.waiting)
	var folders []string
	for _, book := range out.waiting {
		folders = append(folders, book.Folder)
		out.count(book.Wanted())
		if auto := noted(book); auto.Failures > 0 && auto.Asked.Add(pauseAfter(1)).After(out.askFrom) {
			out.askFrom = auto.Asked.Add(pauseAfter(1))
		}
	}
	for _, name := range s.names {
		lib := s.shelves[name]
		if out.tried == nil && lib.Changes != nil {
			if out.tried, err = lib.Changes.TriedStates(folders); err != nil { // of all libraries
				return out, err
			}
		}
		if err := out.look(lib); err != nil {
			return out, err
		}
	}
	return out, nil
}

// look adds what a library has, and whether that may be less than there is.
func (r *round) look(lib *shelf) error {
	// Before the books: a scan that ends in between only makes them more.
	unread, err := lib.unread()
	if err != nil {
		return err
	}
	shut, err := lib.Books.Shut()
	if err != nil {
		return err
	}
	cards, err := lib.Books.Cards()
	if err != nil {
		return err
	}
	names, err := lib.Books.Files()
	if err != nil {
		return err
	}
	for _, card := range cards {
		r.count(card.Clean())
		if err := r.sort(lib, card, names[card.Folder]); err != nil {
			return err
		}
	}
	if len(shut.Told()) > 0 {
		r.shut = joinWith(r.shut, lib.Name)
	}
	if unread {
		now, err := r.s.Progress(lib.Name)
		if err != nil {
			return err
		}
		why := lib.Name
		if now.Err != "" {
			why += ": " + now.Err
		}
		r.unread = joinWith(r.unread, why)
	}
	return nil
}

func joinWith(list, one string) string {
	if list == "" {
		return one
	}
	return list + ", " + one
}

// twinKeys are what two copies of one book have in common: the ASIN, or authors and
// title, the disc or part aside.
func twinKeys(book model.Book) (out []string) {
	if book.ASIN != "" {
		out = append(out, "asin "+book.ASIN)
	}
	title, _, _ := partMark.cut(book.Title)
	if authors := writers(book.Authors); title != "" && authors != "" {
		out = append(out, "name "+title+"\n"+authors)
	}
	return out
}

func (r round) count(book model.Book) {
	for _, key := range twinKeys(book) {
		r.have[key]++
	}
}

// held says why a book is not to be taken in by itself, with more of that or "";
// "" if it is sure. In doubt it is held.
func (r round) held(book model.WaitingBook) (why model.BookHeld, flaw string, err error) {
	owned, err := r.owned(book)
	failure := noted(book).Try
	switch {
	case err != nil:
		return "", "", err
	case owned:
		return model.HeldOwner, "", nil
	case book.Problem != "", mixOf(book) != nil:
		return model.HeldShown, "", nil
	case !r.s.wasRead(book), book.Unchaptered: // joining would lose chapters nobody looked for
		return model.HeldUnread, "", nil
	case holds(failure, book, r.now):
		return failure.End, failure.Flaw, nil
	case r.tried[book.Folder] != "" && !(r.tried[book.Folder] == model.StateFailed && failure.Fails > 0):
		return model.HeldTried, "", nil // what failed for Kontor may be tried again
	}
	if why := r.flaw(book); why != "" {
		return why, "", nil
	}
	if like := r.alike(book); like != "" {
		return model.HeldTwin, like, nil
	}
	switch {
	case r.shut != "":
		return model.HeldLibrary, r.shut, nil
	case r.unread != "":
		return model.HeldScan, r.unread, nil
	case r.care != "":
		return model.HeldCare, r.care, nil
	}
	return r.lengthOff(book), "", nil
}

// owned says whether the owner has begun with the book.
func (r round) owned(book model.WaitingBook) (bool, error) {
	// What he did before Kontor noted it shows in these.
	if noted(book).Owner || book.Draft != nil || book.Search != nil || book.Offer != nil || book.Taken != nil || book.Chosen != nil {
		return true, nil
	}
	if book.Plan == 0 {
		return false, nil
	}
	planned, err := r.s.shelves[book.Library].Changes.Get(book.Plan)
	if errors.Is(err, repos.ErrNoChange) {
		return false, nil
	}
	return planned.State == model.StatePlanned && planned.Origin != model.OriginAuto, err
}

// flaw says what of the book itself holds it.
func (r round) flaw(book model.WaitingBook) model.BookHeld {
	unheard, _ := aside(book)
	switch {
	case len(unheard) > 0, Apart(book.Files[:book.Audio]):
		return model.HeldFolders
	case !allNumbered(book):
		return model.HeldASIN
	case asinOf(book) == "":
		return model.HeldASINs
	case !oneNamed(book), !r.placed(book):
		return model.HeldTags
	case slices.ContainsFunc(twinKeys(book.Wanted()), func(key string) bool { return r.have[key] > 1 }): // itself is one
		return model.HeldTwin
	}
	return ""
}

// placed says whether the tags alone tell where the book goes.
func (r round) placed(book model.WaitingBook) bool {
	if book.AuthorFrom != model.FromTags || book.TitleFrom != model.FromTags || complete(book.Wanted()) != nil {
		return false
	}
	_, err := r.s.shelves[book.Library].place(book.Wanted())
	return err == nil
}

// lengthOff compares the length with what Audible said.
func (r round) lengthOff(book model.WaitingBook) model.BookHeld {
	auto := noted(book)
	off := (book.Length - auto.Length).Abs()
	switch {
	case !answersFor(book), auto.Shop != r.s.shelves[book.Library].Shop:
		return model.HeldAsk
	case auto.Failures > 0:
		return cmp.Or(auto.Miss, model.HeldAsk)
	case auto.Length == 0:
		return model.HeldUnknown
	case off > mostOff:
		return model.HeldLength
	}
	return ""
}

// allNumbered says whether every audio file names something as its ASIN.
func allNumbered(book model.WaitingBook) bool {
	return !slices.ContainsFunc(book.Files[:book.Audio], func(f model.BookFile) bool { return f.Said.ASIN == "" })
}

// asinOf is the ASIN all audio files of a book name, or "".
func asinOf(book model.WaitingBook) string {
	var out string
	for _, file := range book.Files[:book.Audio] {
		if file.Said == nil || !draftASIN.MatchString(file.Said.ASIN) || out != "" && file.Said.ASIN != out {
			return ""
		}
		out = file.Said.ASIN
	}
	return out
}
