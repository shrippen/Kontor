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

// Quick returns at most count books of all libraries for what was typed, those
// whose title or author begins with it first. Blank text finds nothing. It
// matches as the search of a shelf does.
func (s *Service) Quick(text string, count int) ([]Hit, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}

	var found []Hit
	for _, name := range s.names {
		cards, err := s.shelves[name].Books.Cards()
		if err != nil {
			return nil, err
		}
		for _, book := range Find(cards, Query{Text: text, Order: byTitle}) {
			found = append(found, Hit{BookEntry: book, Library: name})
		}
	}
	slices.SortStableFunc(found, func(a, b Hit) int {
		return cmp.Or(natcmp.Compare(fold(a.Title), fold(b.Title)), cmp.Compare(a.Library, b.Library))
	})

	typed := fold(text)
	return model.StartsFirst(found, count, func(h Hit) bool {
		return strings.HasPrefix(fold(h.Title), typed) || slices.ContainsFunc(h.Authors, func(author string) bool { return strings.HasPrefix(fold(author), typed) })
	}), nil
}
