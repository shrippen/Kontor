package books

import (
	"path"
	"time"

	"kontor/internal/model"
)

// A book the owner began with, or that was taken in before, is not taken in by itself. A
// folder tells nothing of that: it gets another name, goes deeper, or swaps places with
// another. So its audio files are kept, each by its name without folders, its size and the
// ASIN it names, and a book is held if half of its files or more are among them:
//
//	Fog/1.mp3 ─ begun ─► "1.mp3", 5 MB, B000000001     later: Ann Lee/Fog/1.mp3 is held
//
// The ASIN is needed: books cut into parts of one length have many files of one name and
// size. Where it is not known, name and size are enough.

const (
	marksKept  = 365 * 24 * time.Hour // since a file was last seen
	marksFresh = 24 * time.Hour       // seen is no more exact than that, to write little
)

type fileKey struct {
	name string
	size int64
}

// marks are the files known, by name and size.
type marks map[fileKey][]model.MarkedFile

func (s *Service) marksOf(books ...model.WaitingBook) (marks, error) {
	var names []string
	for _, book := range books {
		for _, file := range book.Files[:book.Audio] {
			names = append(names, path.Base(file.Name))
		}
	}
	found, err := s.in.Waiting.Marked(names)
	out := marks{}
	for _, one := range found {
		key := fileKey{one.Name, one.Size}
		out[key] = append(out[key], one)
	}
	return out, err
}

// held says what holds a book, by its files, or "".
func (m marks) held(book model.WaitingBook) (out model.BookHeld) {
	known := 0
	for _, file := range book.Files[:book.Audio] {
		found := false
		for _, one := range m[fileKey{path.Base(file.Name), file.Size}] {
			if asin := saidASIN(file); one.ASIN != "" && asin != "" && one.ASIN != asin {
				continue
			}
			found = true
			if out != model.HeldOwner {
				out = one.Why
			}
		}
		if found {
			known++
		}
	}
	if 2*known < book.Audio {
		return ""
	}
	return out
}

// mark keeps the files of a book, unless all are known and were seen of late.
func (s *Service) mark(book model.WaitingBook, why model.BookHeld, known marks) error {
	now := s.in.now()
	var files []model.MarkedFile
	for _, file := range book.Files[:book.Audio] {
		one := model.MarkedFile{Name: path.Base(file.Name), Size: file.Size, ASIN: saidASIN(file), Why: why, Seen: now}
		if !known.fresh(one) {
			files = append(files, one)
		}
	}
	if len(files) == 0 {
		return nil
	}
	return s.in.Waiting.Mark(files, now.Add(-marksKept))
}

func (m marks) fresh(file model.MarkedFile) bool {
	for _, one := range m[fileKey{file.Name, file.Size}] {
		if one.ASIN == file.ASIN && one.Why == file.Why && file.Seen.Sub(one.Seen) < marksFresh {
			return true
		}
	}
	return false
}

func saidASIN(file model.BookFile) string {
	if file.Said == nil {
		return ""
	}
	return file.Said.ASIN
}

// remark keeps the files of a book a round holds: they may be others by now, and those of
// a book begun or taken in before Kontor kept any.
func (r round) remark(book model.WaitingBook, held model.BookHeld) error {
	if held != model.HeldOwner && held != model.HeldTried {
		return nil
	}
	return r.s.mark(book, held, r.marks)
}
