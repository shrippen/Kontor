package books

import (
	"cmp"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.senan.xyz/natcmp"
	"golang.org/x/text/unicode/norm"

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

// Faces returns how lists show the books in these folders of a library, by
// folder; none of one that is no longer there.
func (s *Service) Faces(library string, folders []string) (map[string]model.Face, error) {
	found, err := s.shelf(library)
	if errors.Is(err, ErrNoLibrary) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return found.Books.Faces(folders)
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
	text, series := fold(q.Text), seriesKey(q.Text)
	var found []keyed
	for _, book := range books {
		k := keyOf(book)
		if strings.Contains(k.series, series) || strings.Contains(strings.Join([]string{k.title, k.author, fold(strings.Join(book.Narrators, " "))}, "\n"), text) {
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

// keyed holds a book with its names folded, made once for sorting.
type keyed struct {
	model.BookEntry
	author, series, part, title string
}

func keyOf(book model.BookEntry) keyed {
	k := keyed{BookEntry: book, author: fold(strings.Join(book.Authors, " ")), title: fold(book.Title)}
	if len(book.Series) > 0 {
		k.series, k.part = seriesKey(book.Series[0].Name), book.Series[0].Part
	}
	return k
}

func compare(a, b keyed, order Order) int {
	// "cycle 1" and "cycle 01" are equal as numbers: the letters part them.
	within := cmp.Or(natcmp.Compare(a.series, b.series), cmp.Compare(a.series, b.series), byPart(a.part, b.part), natcmp.Compare(a.title, b.title))
	switch order {
	case byTitle:
		return cmp.Or(natcmp.Compare(a.title, b.title), cmp.Compare(a.author, b.author))
	case bySeries:
		return cmp.Or(alone(a)-alone(b), within, cmp.Compare(a.author, b.author))
	}
	return cmp.Or(cmp.Compare(a.author, b.author), within)
}

// fold is a name as it is searched and sorted: "Mo\u0308we", typed as two signs,
// is "möwe".
func fold(name string) string { return strings.ToLower(norm.NFC.String(name)) }

// seriesKey is what the volumes of one series share, however its name is
// typed: "Möwe " and "möwe" are one.
func seriesKey(name string) string { return model.AnyCaseForm(strings.TrimSpace(name)) }

// leading is the number a part starts with: "1.25" of "1.25-2".
var leading = regexp.MustCompile(`^\d+(\.\d+)?`)

// byPart orders parts by their number as a decimal, so 1.25 goes before 1.5,
// and what follows it, or has none, as names are ordered.
func byPart(a, b string) int {
	x, y := leading.FindString(a), leading.FindString(b)
	if x == "" || y == "" {
		return natcmp.Compare(a, b)
	}
	// Digits with at most one point: they parse.
	n, _ := strconv.ParseFloat(x, 64)
	m, _ := strconv.ParseFloat(y, 64)
	return cmp.Or(cmp.Compare(n, m), natcmp.Compare(a[len(x):], b[len(y):]))
}

// seriesSum is a series as the whole library has it.
type seriesSum struct {
	name  string // as most of its books spell it
	count int
}

// sumSeries sums up the series of books by their key.
func sumSeries(books []model.BookEntry) map[string]seriesSum {
	spelt := map[string]map[string]int{}
	for _, book := range books {
		key := keyOf(book).series
		if key == "" {
			continue
		}
		if spelt[key] == nil {
			spelt[key] = map[string]int{}
		}
		spelt[key][model.FolderForm(strings.TrimSpace(book.Series[0].Name))]++
	}

	out := map[string]seriesSum{}
	for key, names := range spelt {
		var sum seriesSum
		most := 0
		for _, name := range slices.Sorted(maps.Keys(names)) {
			sum.count += names[name]
			if names[name] > most {
				sum.name, most = name, names[name]
			}
		}
		out[key] = sum
	}
	return out
}

// alone is 1 for a book of no series, which then sorts last.
func alone(k keyed) int {
	if k.series == "" {
		return 1
	}
	return 0
}

// Group are books that stand together: the volumes of a series.
type Group struct {
	Series string // "" for books of none
	Count  int    // how many the series has, also those a search leaves out; of no series those found
	Books  []model.BookEntry
}

// BySeries returns the books with text in them, see Query, as groups on pages
// of about size.
func BySeries(books []model.BookEntry, text string, size int) [][]Group {
	pages := grouped(Find(books, Query{Text: text, Order: bySeries}), size)

	// A series is named and counted by all its books, found or not.
	sums := sumSeries(books)
	for _, page := range pages {
		for i, group := range page {
			if group.Series == "" {
				continue
			}
			sum := sums[keyOf(group.Books[0]).series]
			page[i].Series, page[i].Count = sum.name, sum.count
		}
	}
	return pages
}

// grouped puts books in the order bySeries on pages of about size, no series
// torn apart; one longer than size has a page of its own. Only the books of no
// series, which come last, go on from page to page.
func grouped(books []model.BookEntry, size int) [][]Group {
	var pages [][]Group
	room := 0 // on the last page
	add := func(group Group) {
		if len(group.Books) > room {
			pages, room = append(pages, nil), size
		}
		pages[len(pages)-1] = append(pages[len(pages)-1], group)
		room -= len(group.Books)
	}

	for len(books) > 0 {
		series := keyOf(books[0]).series
		end := 1
		for end < len(books) && keyOf(books[end]).series == series {
			end++
		}
		of := books[:end]
		books = books[end:]
		if series != "" {
			add(Group{Series: of[0].Series[0].Name, Count: end, Books: of})
			continue
		}
		for len(of) > 0 {
			fits := room
			if fits <= 0 {
				fits = size
			}
			part := of[:min(fits, len(of))]
			add(Group{Count: end, Books: part})
			of = of[len(part):]
		}
	}
	return pages
}

// Row is the other books of the series of a book.
type Row struct {
	Series string // its name, as most of its books spell it
	Near   []model.BookEntry
	All    int // how many there are, Near or not
}

// Volumes returns the other books of the series of a book in their order: up
// to most of those around it. None without a series.
func (s *Service) Volumes(library string, book model.BookEntry, most int) (Row, error) {
	cards, err := s.Cards(library)
	if err != nil {
		return Row{}, err
	}
	out := Row{Series: sumSeries(cards)[keyOf(book).series].name}
	out.Near, out.All = volumes(cards, book, most)
	return out, nil
}

func volumes(cards []model.BookEntry, book model.BookEntry, most int) (near []model.BookEntry, all int) {
	series := keyOf(book).series
	if series == "" {
		return nil, 0
	}
	var row []model.BookEntry
	for _, card := range cards {
		if keyOf(card).series == series {
			row = append(row, card)
		}
	}
	row = Find(row, Query{Order: bySeries})

	at := slices.IndexFunc(row, func(card model.BookEntry) bool { return card.Folder == book.Folder })
	if at >= 0 {
		row = slices.Delete(row, at, at+1)
	}
	from := max(0, min(at-most/2, len(row)-most))
	return row[from:min(from+most, len(row))], len(row)
}
