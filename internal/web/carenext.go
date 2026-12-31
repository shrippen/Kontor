package web

import (
	"net/url"
	"slices"
	"strings"

	"kontor/internal/model"
)

// Acting on a finding right in the maintenance list, and going on to the next
// album on the page it leads to.

// careAct is the first step of a finding for one album.
type careAct struct {
	Word  string // key of the words of the button
	URL   string
	Post  bool
	Field string // a hidden field of the form, or ""
	Value string
}

// acting says what can be done now.
type acting struct{ rename bool }

// findingField in the address is the finding the album was in: the page leads on
// in it, and once the album has left it, says so.
const findingField = "fund"

// withFinding adds the finding to an address, "" adds none.
func withFinding(address string, kind model.HintKind) string {
	if kind == "" {
		return address
	}
	sign := "?"
	if strings.Contains(address, "?") {
		sign = "&"
	}
	return address + sign + url.Values{findingField: {string(kind)}}.Encode()
}

// findingOf is the finding a form or an address names, if it is one of kinds.
func findingOf(values url.Values, kinds ...model.HintKind) model.HintKind {
	if kind := model.HintKind(values.Get(findingField)); slices.Contains(kinds, kind) {
		return kind
	}
	return ""
}

// left is the finding once nothing of it is to be done on the page of the album.
func left(todo int, kind model.HintKind) model.HintKind {
	if todo > 0 {
		return ""
	}
	return kind
}

// heldIn is the finding a write may take the album out of, asked before it: the
// one it came from, else the first that holds it, "" for none.
func (s *server) heldIn(folder string, from model.HintKind, kinds ...model.HintKind) model.HintKind {
	hints, err := s.Library.Hints()
	if err != nil {
		return "" // the page does without what follows
	}
	for _, kind := range append([]model.HintKind{from}, kinds...) {
		if _, holds := followers(hints, kind, folder); holds {
			return kind
		}
	}
	return ""
}

// tagHints are the findings dealt with by the tags.
var tagHints = []model.HintKind{model.HintYear, model.HintNoPath}

// careActs are the findings whose first step the list offers; nil for a row
// with none.
var careActs = map[model.HintKind]func(*model.Hint, acting) *careAct{
	model.HintCover: func(h *model.Hint, _ acting) *careAct {
		return &careAct{Word: "pictures.look", URL: coverPagePath + "-suchen/" + escapePath(h.Card.Folder), Post: true}
	},
	model.HintNoLyrics: func(h *model.Hint, _ acting) *careAct {
		return &careAct{Word: "lyrics.search", URL: lyricsPath + "-suchen/" + escapePath(h.Card.Folder), Post: true}
	},
	model.HintEnding: func(h *model.Hint, can acting) *careAct {
		if !can.rename || !slices.ContainsFunc(h.Misnamed, renamable) {
			return nil
		}
		return &careAct{Word: "upkeep.act.ending", URL: endingPath, Post: true, Field: "album", Value: h.Card.Folder}
	},
	model.HintYear:   fixTags,
	model.HintNoPath: fixTags,
	model.HintPlain: func(h *model.Hint, _ acting) *careAct {
		return &careAct{Word: "upkeep.act.plain", URL: carePage(model.HintPlain, h.Card)}
	},
}

func renamable(m model.Misnamed) bool { return m.Format.Renamable() }

// fixTags leads to the comparison with MusicBrainz, or, for an album without a
// release there, to its tags.
func fixTags(h *model.Hint, _ acting) *careAct {
	word := "edit.title"
	if h.Card.ReleaseID != "" {
		word = "compare.title"
	}
	return &careAct{Word: word, URL: carePage(h.Kind, h.Card)}
}

// carePage is the page on which an album of a finding is dealt with.
func carePage(kind model.HintKind, card model.Card) string {
	switch kind {
	case model.HintCover:
		return coverPageURL(card.Folder)
	case model.HintNoLyrics:
		return lyricsURL(card.Folder)
	case model.HintEnding:
		return endingURL(card.Folder)
	case model.HintPlain:
		return plainPath + "?album=" + url.QueryEscape(card.Folder)
	}
	// Two findings lead there: which one is gone on with, the address says.
	if card.ReleaseID != "" {
		return withFinding(compareURL(card.Folder), kind)
	}
	return withFinding(editURL(card.Folder), kind)
}

// actsOf are the acts of the rows listed, by folder; nil if none has one.
func (s *server) actsOf(kind model.HintKind, rows []*model.Hint) (map[string]*careAct, error) {
	act := careActs[kind]
	if act == nil || len(rows) == 0 {
		return nil, nil
	}
	var can acting
	if kind == model.HintEnding {
		edit, err := s.Library.Editing(rows[0].Card.Folder)
		if err != nil {
			return nil, err
		}
		can.rename = edit.Can
	}

	var out map[string]*careAct
	for _, row := range rows {
		one := act(row, can)
		if one == nil {
			continue
		}
		if out == nil {
			out = map[string]*careAct{}
		}
		out[row.Card.Folder] = one
	}
	return out, nil
}

// careNext is what follows the album of a page in its finding.
type careNext struct {
	Kind model.HintKind
	Left int         // other albums in the finding
	Card *model.Card // the next of them, nil for none
	URL  string      // of its page
	Done bool        // the album left the finding by what was done here
}

// List is the finding in the maintenance.
func (n careNext) List() string { return "/wartung?art=" + string(n.Kind) + "#liste" }

// nextCare tells what follows an album in its finding: the one it came from,
// which may be behind it now, else the first of kinds that holds it. nil:
// nothing to say. In the order of the list, by folder, the next is the first
// after it, at the end the first.
func (s *server) nextCare(folder string, from model.HintKind, kinds ...model.HintKind) (*careNext, error) {
	hints, err := s.Library.Hints()
	if err != nil {
		return nil, err
	}
	if from != "" {
		if next, holds := followers(hints, from, folder); !holds {
			next.Done = true
			return next, nil
		}
	}

	for _, kind := range append([]model.HintKind{from}, kinds...) {
		if next, holds := followers(hints, kind, folder); holds && next.Card != nil {
			return next, nil
		}
	}
	return nil, nil
}

// followers is the finding without this album, and whether it held it.
func followers(hints []model.Hint, kind model.HintKind, folder string) (*careNext, bool) {
	out, holds := &careNext{Kind: kind}, false
	var first, after *model.Card
	for i := range hints {
		h := &hints[i]
		if h.Kind != kind {
			continue
		}
		if h.Card.Folder == folder {
			holds = true
			continue
		}
		out.Left++
		if first == nil || strings.Compare(h.Card.Folder, first.Folder) < 0 {
			first = &h.Card
		}
		if h.Card.Folder > folder && (after == nil || h.Card.Folder < after.Folder) {
			after = &h.Card
		}
	}
	if after == nil {
		after = first
	}
	if after != nil {
		out.Card, out.URL = after, carePage(kind, *after)
	}
	return out, holds
}
