package books

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"go.senan.xyz/natcmp"

	"kontor/internal/model"
)

// Cards returns every book of a library as lists show it.
func (s *Service) Cards(library string) ([]model.BookEntry, error) {
	found, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	return found.Books.Cards()
}

// Arrived is a book with when it came in through Kontor.
type Arrived struct {
	model.BookEntry
	Library string
	Added   time.Time
}

// Latest returns the books of all libraries that came in last, up to count,
// the newest first, and how many books there are.
func (s *Service) Latest(count int) (latest []Arrived, all int, err error) {
	for _, name := range s.names {
		cards, err := s.shelves[name].Books.Cards()
		if err != nil {
			return nil, 0, err
		}
		came, err := s.shelves[name].Books.Arrived()
		if err != nil {
			return nil, 0, err
		}
		all += len(cards)
		for _, book := range cards {
			if at, ok := came[book.Folder]; ok {
				latest = append(latest, Arrived{BookEntry: book, Library: name, Added: at})
			}
		}
	}
	slices.SortStableFunc(latest, func(a, b Arrived) int { return b.Added.Compare(a.Added) })
	return latest[:min(count, len(latest))], all, nil
}

// Book returns a book with its description, chapters and files.
func (s *Service) Book(library, folder string) (model.BookEntry, error) {
	found, err := s.shelf(library)
	if err != nil {
		return model.BookEntry{}, err
	}
	book, err := found.Books.Get(folder)
	slices.SortFunc(book.Files, func(a, b model.BookFile) int {
		return cmp.Or(natcmp.Compare(a.Name, b.Name), cmp.Compare(a.Name, b.Name))
	})
	return book, err
}

// Thumb returns the small cover of a book; empty if there is none.
func (s *Service) Thumb(library, folder string) ([]byte, error) {
	found, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	return found.Books.Thumb(folder)
}

// Order is how a list of books is sorted.
type Order string

const (
	byAuthor Order = "author" // then series, part, title
	bySeries Order = "series" // then part; books of none last
	byTitle  Order = "title"
)

// Orders are all orders, the usual one first.
var Orders = []Order{byAuthor, bySeries, byTitle}

// Query picks books out of a list.
type Query struct {
	Text  string // in title, series or a name, any case; "" picks all
	Order Order
}

// Find returns the books that fit q, in its order.
func Find(books []model.BookEntry, q Query) []model.BookEntry {
	text := strings.ToLower(q.Text)
	var found []keyed
	for _, book := range books {
		k := keyOf(book)
		if strings.Contains(strings.Join([]string{k.title, k.author, k.series, strings.ToLower(strings.Join(book.Narrators, " "))}, "\n"), text) {
			found = append(found, k)
		}
	}

	slices.SortFunc(found, func(a, b keyed) int { return cmp.Or(compare(a, b, q.Order), cmp.Compare(a.Folder, b.Folder)) })
	out := make([]model.BookEntry, len(found))
	for i, k := range found {
		out[i] = k.BookEntry
	}
	return out
}

// keyed holds a book with its names in lower case, made once for sorting.
type keyed struct {
	model.BookEntry
	author, series, part, title string
}

func keyOf(book model.BookEntry) keyed {
	k := keyed{BookEntry: book, author: strings.ToLower(strings.Join(book.Authors, " ")), title: strings.ToLower(book.Title)}
	if len(book.Series) > 0 {
		k.series, k.part = strings.ToLower(book.Series[0].Name), book.Series[0].Part
	}
	return k
}

func compare(a, b keyed, order Order) int {
	within := cmp.Or(natcmp.Compare(a.series, b.series), natcmp.Compare(a.part, b.part), natcmp.Compare(a.title, b.title))
	switch order {
	case byTitle:
		return cmp.Or(natcmp.Compare(a.title, b.title), cmp.Compare(a.author, b.author))
	case bySeries:
		return cmp.Or(alone(a)-alone(b), within, cmp.Compare(a.author, b.author))
	}
	return cmp.Or(cmp.Compare(a.author, b.author), within)
}

// alone is 1 for a book of no series, which then sorts last.
func alone(k keyed) int {
	if k.series == "" {
		return 1
	}
	return 0
}
