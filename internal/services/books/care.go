package books

import (
	"path"

	"golang.org/x/text/unicode/norm"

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

	claims := map[string]int{} // folder → books that lie there or belong there
	for _, book := range cards {
		if book.Again {
			unread++
		}
		claims[sameName(book.Folder)]++
		found := hintsOf(lib.Library, book)
		for _, h := range found {
			if h.Kind == model.BookHintFolder {
				claims[sameName(h.Want)]++
			}
		}
		hints = append(hints, found...)
	}
	for i, h := range hints {
		hints[i].Taken = h.Want != "" && claims[sameName(h.Want)] > 1
	}
	return hints, unread, nil
}

// sameName gives names that differ only in their Unicode form ("ö" as one or
// two code points) one form: they look the same.
func sameName(folder string) string { return norm.NFC.String(folder) }

// hintsOf says of one book only what is known: a cover may lie in what could
// not be read, and a book without a readable file has no tags.
func hintsOf(lib Library, book model.BookEntry) []model.BookHint {
	var out []model.BookHint
	add := func(kind model.HintKind, want string) {
		out = append(out, model.BookHint{Kind: kind, Book: book, Want: want})
	}

	if book.Audio > 1 || "."+book.Format != m4b {
		add(model.BookHintFiles, "")
	}
	if book.Broken < book.Audio {
		to, err := lib.place(book.Clean())
		switch want := path.Dir(to); {
		case err != nil:
			add(model.BookHintNoPath, "")
		case sameName(want) != sameName(book.Folder):
			add(model.BookHintFolder, want)
		}
		if book.ASIN == "" {
			add(model.BookHintASIN, "")
		}
	}
	if book.Color == "" && !book.Again {
		add(model.BookHintCover, "")
	}
	if book.DescOther {
		add(model.BookHintDesc, "")
	}
	return out
}
