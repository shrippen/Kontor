package web

import (
	"net/http"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

func carePath(library string) string { return shelfPath(library) + "/wartung" }

type careData struct {
	Library  string
	Empty    bool // no book was read yet
	Partial  bool // not all books are read: no hint to move one is told
	Books    int  // with at least one hint
	Hints    int
	Unread   int           // books the last scan could not read in full
	Blocks   []books.Block // what holds the inbox
	Findings []finding
	Kind     model.HintKind // the kind listed below, or ""
	Rows     []model.BookHint
	More     string // link to the next rows, or ""
	fixData
}

// carePage is the maintenance page of a library of audiobooks (G-07).
func (s *server) carePage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("library")
	hints, unread, err := s.books.Hints(name)
	if err != nil {
		s.fail(w, err)
		return
	}

	byKind := map[model.HintKind][]model.BookHint{}
	folders := map[string]bool{}
	for _, h := range hints {
		byKind[h.Kind] = append(byKind[h.Kind], h)
		folders[h.Book.Folder] = true
	}
	data := careData{Library: name, Partial: s.books.Partial(name), Books: len(folders), Hints: len(hints), Unread: unread, Findings: findings(model.BookHintKinds, byKind)}
	if len(hints) == 0 {
		cards, err := s.books.Cards(name)
		if err != nil {
			s.fail(w, err)
			return
		}
		data.Empty = len(cards) == 0
	}

	if data.Blocks, err = s.books.Blocks(name); err != nil {
		s.fail(w, err)
		return
	}

	kind := model.HintKind(r.URL.Query().Get("art"))
	if rows := byKind[kind]; len(rows) > 0 {
		slices.SortFunc(rows, func(a, b model.BookHint) int { return strings.Compare(a.Book.Folder, b.Book.Folder) })
		data.Kind = kind
		data.Rows, data.More = upkeepPage(r, carePath(name), kind, rows)
	}
	if data.fixData, err = s.fixOf(r, name, data.Kind); err != nil {
		s.fail(w, err)
		return
	}
	s.showBooks(w, r, "buchwartung", "nav.upkeep", data)
}
