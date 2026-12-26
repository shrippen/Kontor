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
	old     string                       // a library whose catalogue lacks what is needed here
	unclear []unclear                    // books of the libraries that may be any like them
	blocks  []Block                      // books of the libraries that may be any at all
	askFrom time.Time                    // Audible is left alone until then
	marks   marks                        // books that are not taken in by themselves
	undone  map[string]bool              // by library and folder: the imports taken back lately
	stop    model.BookTry                // nothing is taken in until its Stop
}

func (s *Service) newRound(now time.Time) (round, error) {
	out := round{s: s, now: now, have: map[string]int{}}
	var err error
	if out.waiting, err = s.in.Waiting.All(); err != nil {
		return out, err
	}
	if out.marks, err = s.marksOf(out.waiting...); err != nil {
		return out, err
	}
	out.stop = stopOf(out.waiting)
	var folders []string
	for _, book := range out.waiting {
		folders = append(folders, book.Folder)
		wanted := book.Wanted()
		out.count([]model.BookSaid{{Title: wanted.Title, Authors: wanted.Authors, ASIN: wanted.ASIN}})
		if auto := noted(book); auto.Failures > 0 && auto.Asked.Add(pauseAfter(1)).After(out.askFrom) {
			out.askFrom = auto.Asked.Add(pauseAfter(1))
		}
	}
	for _, name := range s.names {
		lib := s.shelves[name]
		if out.tried == nil && lib.Changes != nil {
			newest, err := lib.Changes.List(lately) // of all libraries
			if err != nil {
				return out, err
			}
			out.undone = undos(newest)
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
	if err := r.state(lib); err != nil {
		return err
	}
	cards, err := lib.Books.Cards()
	if err != nil {
		return err
	}
	return r.add(lib, cards)
}

// state notes whether a library shows less than it has. No folder is touched.
func (r *round) state(lib *shelf) error {
	unread, err := lib.unread()
	if err != nil {
		return err
	}
	shut, err := lib.Books.Shut()
	if err != nil {
		return err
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

// count counts one book, by all its files name.
func (r round) count(names []model.BookSaid) {
	seen := map[string]bool{}
	for _, one := range names {
		for _, key := range twinKeys(model.Book{Title: one.Title, Authors: one.Authors, ASIN: one.ASIN}.Clean()) {
			seen[key] = true
		}
	}
	for key := range seen {
		r.have[key]++
	}
}

// held says why a book is not to be taken in by itself, with more of that or "";
// "" if it is sure. In doubt it is held.
func (r round) held(book model.WaitingBook) (why model.BookHeld, flaw string, err error) {
	why, flaw, err = r.judged(book)
	// Nothing in preview goes in by itself, and no page says why. Whose a book is
	// counts still, should it move to auto.
	if err == nil && laneOf(book.Folder) == model.LanePreview && why != model.HeldOwner && why != model.HeldTried {
		return model.HeldShown, "", nil
	}
	return why, flaw, err
}

// judged is held without regard to the lane.
func (r round) judged(book model.WaitingBook) (why model.BookHeld, flaw string, err error) {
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
		why, err := r.begunBy(book)
		return why, "", err // what failed for Kontor may be tried again
	}
	if why := r.flaw(book); why != "" {
		return why, "", nil
	}
	if like := r.alike(book); like != "" {
		return model.HeldTwin, like, nil
	}
	if all := r.halts(); len(all) > 0 {
		return all[0].Why, all[0].Flaw, nil
	}
	return cmp.Or(r.kept(book), r.lengthOff(book)), "", nil
}

// begunBy labels a book a change holds. A move within the inbox that is not over, as
// between the lanes, is no try: the book only waits until it is, as while its files
// change. An import, over or not, is one and is never repeated by itself.
func (r round) begunBy(book model.WaitingBook) (model.BookHeld, error) {
	lib := r.s.shelves[book.Library]
	if !r.tried[book.Folder].Open() || lib == nil {
		return model.HeldTried, nil
	}
	id, _, err := lib.Changes.Tried(book.Folder)
	if err != nil {
		return "", err
	}
	if id == 0 {
		return model.HeldMoving, nil // it ended since the round began: the next one judges
	}
	change, err := lib.Changes.Get(id)
	if err != nil {
		return "", err
	}
	outside := func(step model.Step) bool {
		return !model.WithinInbox(step.From.Root, step.To.Root)
	}
	if slices.ContainsFunc(change.Steps, outside) {
		return model.HeldTried, nil
	}
	return model.HeldMoving, nil
}

// owned says whether the owner has begun with the book.
func (r round) owned(book model.WaitingBook) (bool, error) {
	// What he did before Kontor noted it shows in these.
	if noted(book).Owner || book.Draft != nil || book.Search != nil || book.Offer != nil || book.Taken != nil || book.Chosen != nil {
		return true, nil
	}
	lib := r.s.shelves[book.Library]
	if book.Plan == 0 || lib == nil {
		return false, nil
	}
	planned, err := lib.Changes.Get(book.Plan)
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
