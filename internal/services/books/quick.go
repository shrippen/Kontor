package books

import (
	"cmp"
	"slices"
	"strings"

	"go.senan.xyz/natcmp"

	"kontor/internal/model"
)

// Hit is a book the search from anywhere found, with its library.
type Hit struct {
	model.BookEntry
	Library string
}

// Found is what the search from anywhere found on the shelves.
type Found struct {
	Books     []Hit
	Count     int      // of all, shown or not
	Libraries []string // those that hold any
}

// Quick returns at most count books of all libraries for what was typed: a
// title, then an author, named just so first, then those that begin with it.
// Blank text finds nothing. It matches as the search of a shelf does.
func (s *Service) Quick(text string, count int) (Found, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Found{}, nil
	}

	var found []Hit
	var libraries []string
	for _, name := range s.names {
		cards, err := s.shelves[name].Books.Cards()
		if err != nil {
			return Found{}, err
		}
		books := Find(cards, Query{Text: text, Order: byTitle})
		if len(books) > 0 {
			libraries = append(libraries, name)
		}
		for _, book := range books {
			found = append(found, Hit{BookEntry: book, Library: name})
		}
	}
	slices.SortStableFunc(found, func(a, b Hit) int {
		return cmp.Or(natcmp.Compare(fold(a.Title), fold(b.Title)), cmp.Compare(a.Library, b.Library))
	})

	typed := fold(text)
	begins := func(name string) bool { return strings.HasPrefix(fold(name), typed) }
	ranked := model.Ranked(found, count,
		func(h Hit) bool { return fold(h.Title) == typed },
		func(h Hit) bool {
			return slices.ContainsFunc(h.Authors, func(a string) bool { return fold(a) == typed })
		},
		func(h Hit) bool { return begins(h.Title) || slices.ContainsFunc(h.Authors, begins) })
	return Found{Books: ranked, Count: len(found), Libraries: libraries}, nil
}
