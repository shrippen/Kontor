package books

import (
	"errors"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// round is what sure depends on besides the book itself, read once for all of them.
type round struct {
	s       *Service
	waiting []model.WaitingBook
	tried   map[string]model.ChangeState // by folder: what lay there came in before
	have    map[string]int               // the books of libraries and inbox, by twinKeys
	shut    bool                         // folders of a library cannot be read
	partial bool                         // a library is not all read yet
	askFrom time.Time                    // Audible is left alone until then
}

func (s *Service) newRound() (round, error) {
	out := round{s: s, have: map[string]int{}}
	var err error
	if out.waiting, err = s.in.Waiting.All(); err != nil {
		return out, err
	}
	var folders []string
	for _, book := range out.waiting {
		folders = append(folders, book.Folder)
		out.count(book.Wanted())
		if auto := noted(book); auto.Failures > 0 && auto.Asked.Add(askPause).After(out.askFrom) {
			out.askFrom = auto.Asked.Add(askPause)
		}
	}
	for _, name := range s.names {
		lib := s.shelves[name]
		if out.tried == nil && lib.Changes != nil {
			if out.tried, err = lib.Changes.TriedStates(folders); err != nil { // of all libraries
				return out, err
			}
		}
		shut, err := lib.Books.Shut()
		if err != nil {
			return out, err
		}
		cards, err := lib.Books.Cards()
		if err != nil {
			return out, err
		}
		for _, card := range cards {
			out.count(card.Clean())
		}
		out.shut = out.shut || len(shut.Told()) > 0
		out.partial = out.partial || lib.partial.Load()
	}
	return out, nil
}

// twinKeys are what two copies of one book have in common: the ASIN, or title and
// authors.
func twinKeys(book model.Book) (out []string) {
	if book.ASIN != "" {
		out = append(out, "asin "+book.ASIN)
	}
	if title, authors := oneName(book.Title), writers(book.Authors); title != "" && authors != "" {
		out = append(out, "name "+title+"\n"+authors)
	}
	return out
}

func (r round) count(book model.Book) {
	for _, key := range twinKeys(book) {
		r.have[key]++
	}
}

// held says why a book is not to be taken in by itself, or "" if it is sure. In
// doubt it is held. errLater means that cannot be told yet.
func (r round) held(book model.WaitingBook) (model.BookHeld, error) {
	auto := noted(book)
	if owned, err := r.owned(book); err != nil || owned {
		return model.HeldShown, err
	}
	switch {
	case auto.End != "" && auto.Files == shown(filesOf(book)):
		return auto.End, nil
	case r.tried[book.Folder] != "":
		return model.HeldTried, nil
	}
	if why := r.flaw(book); why != "" {
		return why, nil
	}
	if r.shut {
		return model.HeldLibrary, nil
	}
	if r.partial {
		return "", errLater
	}
	return r.lengthOff(book), nil
}

// owned says whether the page tells of the book by itself why it waits, or the owner
// has begun with it.
func (r round) owned(book model.WaitingBook) (bool, error) {
	if book.Problem != "" || !r.s.wasRead(book) || mixOf(book) != nil {
		return true, nil
	}
	if book.Draft != nil || book.Search != nil || book.Offer != nil || book.Taken != nil || book.Chosen != nil {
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
	case asinOf(book) == "":
		return model.HeldASIN
	case !r.placed(book):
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
		return model.HeldAway
	case auto.Length == 0:
		return model.HeldUnknown
	case off > mostOff:
		return model.HeldLength
	}
	return ""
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
