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
	Hints    int
	Blocks   []books.Block // what holds the inbox
	Held     []reason      // see holdups
	Failing  []failing
	NotOver  model.NotOver
	Halts    []books.Halt // see toTell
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
	read, err := s.books.Read(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	hints := read.Hints()

	byKind := map[model.HintKind][]int{} // by number, as each hint is large
	for i := range hints {
		byKind[hints[i].Kind] = append(byKind[hints[i].Kind], i)
	}
	data := careData{Library: name, Gaps: gaps, Hints: len(hints), Findings: findings(model.BookHintKinds, byKind)}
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

	if data.Held, err = s.holdups(); err != nil {
		s.fail(w, err)
		return
	}
	if data.Failing, err = s.failing(); err != nil {
		s.fail(w, err)
		return
	}
	if data.NotOver, err = s.history.NotOver(); err != nil {
		s.fail(w, err)
		return
	}
	data.Halts = toTell(haltsOf(data.Held, name))

	// What the page can put right stands first.
	slices.SortStableFunc(data.Findings, func(a, b finding) int { return cmp.Compare(rankOf(a.Kind), rankOf(b.Kind)) })
	kind := picked(r, data.Findings)
	if found := byKind[kind]; len(found) > 0 {
		rows := make([]model.BookHint, len(found))
		for i, at := range found {
			rows[i] = hints[at]
		}
		slices.SortFunc(rows, func(a, b model.BookHint) int { return strings.Compare(a.Book.Folder, b.Book.Folder) })
		data.Kind = kind
		data.Rows, data.More = upkeepPage(r, carePath(name), kind, rows)
	}
	if data.fixData, err = s.fixOf(r, read, name, data.Kind); err != nil {
		s.fail(w, err)
		return
	}
	if data.SendTo != "" {
		http.Redirect(w, r, carePath(name)+data.SendTo, http.StatusFound)
		return
	}
	s.showBooks(w, r, "buchwartung", "nav.upkeep", data)
}
