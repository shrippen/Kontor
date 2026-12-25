package books

import (
	"path"
	"slices"
	"time"

	"kontor/internal/model"
)

// A book the owner began with, or that was taken in before, is not taken in by itself. A
// folder tells nothing of that: it gets another name, goes deeper, is split, or swaps
// places with another. So the ASIN its files name is kept, and any book with it is held:
//
//	Fog/1.mp3 ─ begun ─► B000000001     later: Ann Lee/Fog/CD2/1.mp3 is held
//
// Of a file without one its name without folders and its size are kept, and a book is held
// if half of its files or more are among them. That is less sure: books cut into parts of
// one length share many names and sizes.
//
// In its own folder a book is held whatever its files say by now. With another ASIN there
// it is held, but not kept: it is another book, and free once it lies elsewhere.
//
// Some things these marks miss. Bars make up for them: an ASIN kept under a name no file
// has ("/B000000001"). A bar, like a single file known by name and size that names an ASIN
// by now, only keeps a book that would be taken in (also). It changes nothing that is
// noted of any book.

const (
	marksKept  = 365 * 24 * time.Hour // since a book was last seen
	marksFresh = 24 * time.Hour       // seen is no more exact than that, to write little
	// lately is how many of the newest changes are looked at for one taken back that is
	// not kept yet: the owner may move its folder before the next look.
	lately = 100
	// barName begins the name a bar is kept under.
	barName = "/"
)

// markKey is what a file is known by: its ASIN, or its name and size.
type markKey struct {
	asin, name string
	size       int64
}

func fileMark(file model.BookFile) markKey {
	if file.Said != nil && file.Said.ASIN != "" {
		return markKey{asin: file.Said.ASIN}
	}
	return markKey{name: path.Base(file.Name), size: file.Size}
}

type marks map[markKey][]model.MarkedBook

func (s *Service) marksOf(books ...model.WaitingBook) (marks, error) {
	var asins, names []string
	for _, book := range books {
		for _, file := range book.Files[:book.Audio] {
			// A file marked before it had an ASIN is known by its name.
			asin := fileMark(file).asin
			asins, names = append(asins, asin), append(names, path.Base(file.Name), barName+asin)
		}
	}
	found, err := s.in.Waiting.Marked(asins, names)
	out := marks{}
	for _, one := range found {
		key := markKey{one.ASIN, one.Name, one.Size}
		out[key] = append(out[key], one)
	}
	return out, err
}

// held says what holds a book wherever it lies, or "", and the ASIN that does, if one does.
func (m marks) held(book model.WaitingBook) (why model.BookHeld, of string) {
	known := 0
	var byName model.BookHeld
	for _, file := range book.Files[:book.Audio] {
		if asin := fileMark(file).asin; asin != "" && why != model.HeldOwner {
			for _, one := range m[markKey{asin: asin}] {
				why, of = firmer(why, one.Why), asin
			}
		}
		named := m[markKey{name: path.Base(file.Name), size: file.Size}]
		for _, one := range named {
			byName = firmer(byName, one.Why)
		}
		if len(named) > 0 {
			known++
		}
	}
	if why == "" && 2*known >= book.Audio {
		why = byName
	}
	return why, of
}

func barKey(asin string) markKey { return markKey{name: barName + asin} }

// found are the bars that hold a book, each ASIN once: those there are, else one to be
// made for a file known by name and size. That one tells only that it may be the same book.
func (m marks) found(book model.WaitingBook) (out []model.MarkedBook) {
	seen := map[string]bool{}
	for _, file := range book.Files[:book.Audio] {
		asin := fileMark(file).asin
		if asin == "" || seen[asin] {
			continue
		}
		bars := m[barKey(asin)]
		if len(bars) == 0 && len(m[markKey{name: path.Base(file.Name), size: file.Size}]) > 0 {
			bars = []model.MarkedBook{{Name: barName + asin, Why: model.HeldTwin}}
		}
		seen[asin] = len(bars) > 0
		out = append(out, bars...)
	}
	return out
}

// also says why a book that is sure by all else waits all the same, or "": the surest of
// what its bars say.
func (m marks) also(book model.WaitingBook) (why model.BookHeld) {
	for _, one := range m.found(book) {
		if why == "" || why == model.HeldTwin || one.Why == model.HeldOwner {
			why = one.Why
		}
	}
	return why
}

// bar holds books with this ASIN. It forgets no marks: only keep does.
func (s *Service) bar(asin string, why model.BookHeld) error {
	if asin == "" {
		return nil
	}
	one := model.MarkedBook{Name: barName + asin, Why: why, Seen: s.in.now()}
	return s.in.Waiting.Mark([]model.MarkedBook{one}, time.Time{})
}

// keepBars makes the bars of a book that also holds, so it waits when the file that told
// is gone, and has those of one that still lies there be seen.
func (s *Service) keepBars(book model.WaitingBook, known marks) error {
	var due []model.MarkedBook
	for _, one := range known.found(book) {
		if s.in.now().Sub(one.Seen) < marksFresh {
			continue
		}
		one.Seen = s.in.now()
		due = append(due, one)
	}
	if len(due) == 0 {
		return nil
	}
	return s.in.Waiting.Mark(due, time.Time{}) // as bar
}

// barBegun bars a book the owner began with whose files are about to leave its folder. The
// looks mark nothing while not all of it is read, as when its chapters cannot be.
func (s *Service) barBegun(book model.WaitingBook) error {
	owned, err := round{s: s}.owned(book)
	asin := asinOf(book)
	if err != nil || !owned || asin != noted(book).Of {
		return err // with another ASIN it is another book
	}
	// Not again at every pass while its files are copied in.
	known, err := s.marksOf(book)
	fresh := func(one model.MarkedBook) bool { return s.in.now().Sub(one.Seen) < marksFresh }
	if err != nil || slices.ContainsFunc(known[barKey(asin)], fresh) {
		return err
	}
	return s.bar(asin, model.HeldOwner)
}

// firmer is the reason to tell of two.
func firmer(a, b model.BookHeld) model.BookHeld {
	if a == model.HeldOwner {
		return a
	}
	return b
}

// all marks a book by each of its files.
func (s *Service) all(book model.WaitingBook, why model.BookHeld) (out []model.MarkedBook) {
	seen := map[markKey]bool{}
	for _, file := range book.Files[:book.Audio] {
		if key := fileMark(file); !seen[key] {
			seen[key] = true
			out = append(out, model.MarkedBook{ASIN: key.asin, Name: key.name, Size: key.size, Why: why, Seen: s.in.now()})
		}
	}
	return out
}

// keepTaken marks a book that was taken in: by its files, and by the ASIN its m4b got,
// which the owner may have typed.
func (s *Service) keepTaken(book model.WaitingBook) error {
	if err := s.keep(s.all(book, model.HeldTried)); err != nil {
		return err
	}
	return s.bar(book.Wanted().ASIN, model.HeldTried)
}

func (s *Service) keep(list []model.MarkedBook) error {
	if len(list) == 0 {
		return nil
	}
	return s.in.Waiting.Mark(list, s.in.now().Add(-marksKept))
}

// remark is what to keep of a book after a look: all of one that is held in its folder as
// the book it was, of any other what is known, as it was seen. One not read yet waits: its
// files seem to name no ASIN.
func (r round) remark(book model.WaitingBook, held model.BookHeld) (out []model.MarkedBook) {
	if !r.s.wasRead(book) {
		return nil
	}
	of := noted(book).Of
	here := (held == model.HeldOwner || held == model.HeldTried) && (of == "" || of == asinOf(book))
	for _, one := range r.s.all(book, held) {
		known := r.marks[markKey{one.ASIN, one.Name, one.Size}]
		if here && len(known) == 0 {
			out = append(out, one)
		}
		for _, old := range known {
			if one.Seen.Sub(old.Seen) >= marksFresh {
				old.Seen = one.Seen
				out = append(out, old)
			}
		}
	}
	return out
}

// kept says why a book that nothing else holds is not taken in all the same, or "". It is
// asked last: a second copy is told as that.
func (r round) kept(book model.WaitingBook) model.BookHeld {
	if why, _ := r.marks.held(book); why != "" {
		return why
	}
	lib := r.s.shelves[book.Library]
	if place, err := lib.place(book.Wanted()); err == nil && r.undone[lib.Name+"/"+path.Dir(place)] {
		return model.HeldTried
	}
	return ""
}

// undos are the folders of the libraries whose newest changes were taken back.
func undos(changes []model.Change) map[string]bool {
	out := map[string]bool{}
	for _, one := range changes {
		if one.Kind == model.ChangeUndo {
			out[one.Library+"/"+one.Folder] = true
		}
	}
	return out
}
