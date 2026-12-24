package books

import (
	"iter"
	"path"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// place is where the m4b of a book belongs in the library, by its path rules.
func (l Library) place(book model.Book) (string, error) {
	return l.Paths.Track(plan.BookTags(book), m4b)
}

// Hints says what the books of a library need (G-07), going by the last scan,
// and how many books that could not read in full. Nothing is changed.
func (s *Service) Hints(library string) (hints []model.BookHint, unread int, err error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, 0, err
	}
	cards, err := lib.Books.Cards()
	if err != nil {
		return nil, 0, err
	}

	files, err := lib.Books.Files()
	if err != nil {
		return nil, 0, err
	}

	claims, below := map[string]int{}, map[string]int{} // folder → books that lie or belong there, and below it
	for _, book := range cards {
		claims[sameName(book.Folder)]++
		for folder := range above(sameName(book.Folder)) {
			below[folder]++
		}
	}
	for _, book := range cards {
		if book.Again {
			unread++
		}
		book.Files = audioOf(files[book.Folder])
		found := hintsOf(lib.Library, book, below[sameName(book.Folder)] > 0)
		for _, h := range found {
			if h.Kind == model.BookHintFolder {
				claims[sameName(h.Want)]++
			}
		}
		hints = append(hints, found...)
	}
	for i, h := range hints {
		if h.Kind != model.BookHintFolder {
			continue
		}
		want, others := sameName(h.Want), 1 // itself
		if inside(want, sameName(h.Book.Folder)) {
			others++
		}
		hints[i].Taken = claims[want]+below[want] > others
	}
	return hints, unread, nil
}

// above yields the folders a folder lies in: "A/B" and "A" for "A/B/C".
// The library itself is none of them.
func above(folder string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for up := path.Dir(folder); up != "." && yield(up); {
			up = path.Dir(up)
		}
	}
}

// inside says whether a folder lies somewhere in another one.
func inside(outer, folder string) bool { return strings.HasPrefix(folder, outer+"/") }

func audioOf(files []model.File) []model.BookFile {
	var out []model.BookFile
	for _, file := range files {
		if scan.Music(file.Name) {
			out = append(out, model.BookFile{File: file})
		}
	}
	return out
}

// sameName gives names that differ only in their Unicode form ("ö" as one or
// two code points) one form: they look the same.
func sameName(folder string) string { return norm.NFC.String(folder) }

// hintsOf says of one book only what is known: a cover or a tag may lie in what
// could not be read. Each hint tells the owner to do something, so none is given
// that would harm this book: a folder that holds others is not to be moved.
func hintsOf(lib Library, book model.BookEntry, holds bool) []model.BookHint {
	var out []model.BookHint
	add := func(kind model.HintKind, want string) {
		out = append(out, model.BookHint{Kind: kind, Book: book, Want: want})
	}

	want, placed := "", false // unknown, and whether the rules could tell
	if !book.Again {
		to, err := lib.place(book.Clean())
		want, placed = path.Dir(to), err == nil
		if !placed {
			add(model.BookHintNoPath, "")
		}
	}
	switch {
	case holds || book.Folder == "." || placed && inside(sameName(book.Folder), sameName(want)):
		add(model.BookHintNested, "")
	default:
		if kind := filesHint(book); kind != "" {
			add(kind, "")
		}
		if placed && sameName(want) != sameName(book.Folder) {
			add(model.BookHintFolder, want)
		}
	}
	if book.ASIN == "" && book.Broken < book.Audio {
		add(model.BookHintASIN, "")
	}
	if book.Color == "" && !book.Again {
		add(model.BookHintCover, "")
	}
	if book.DescOther {
		add(model.BookHintDesc, "")
	}
	return out
}

// filesHint is the hint for a book that is not one m4b. The inbox joins it
// unless problemOf, which the inbox goes by, finds something.
func filesHint(book model.BookEntry) model.HintKind {
	if book.Audio == 1 && "."+book.Format == m4b {
		return ""
	}
	switch problemOf(book.Files, book.Broken) {
	case model.BookSeveral:
		return model.BookHintSeveral
	case model.BookBroken:
		return model.BookHintBroken
	}
	return model.BookHintFiles
}
