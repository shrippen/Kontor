package web

import (
	"cmp"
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
	Gaps     model.Gaps
	Books    int // with at least one hint
	Hints    int
	Blocks   []books.Block // what holds the inbox
	Findings []finding
	Kind     model.HintKind // the kind listed below, or ""
	Rows     []model.BookHint
	More     string // link to the next rows, or ""
	fixData
}

// rankOf puts the findings with something to press first.
func rankOf(kind model.HintKind) int {
	switch kind {
	case model.BookHintFolder:
		return 0
	case model.BookHintDesc:
		return 1
	}
	return 2
}

// carePage is the maintenance page of a library of audiobooks (G-07).
func (s *server) carePage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("library")
	// Asked first: a scan that ends meanwhile must not vouch for older findings.
	gaps, err := s.books.Gaps(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	hints, err := s.books.Hints(name)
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
	data := careData{Library: name, Gaps: gaps, Books: len(folders), Hints: len(hints), Findings: findings(model.BookHintKinds, byKind)}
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

	// What the page can put right stands first.
	slices.SortStableFunc(data.Findings, func(a, b finding) int { return cmp.Compare(rankOf(a.Kind), rankOf(b.Kind)) })
	kind := picked(r, data.Findings)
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
