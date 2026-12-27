package web

import (
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/history"
)

// trashPath is the address of the page of the trash.
const trashPath = "/papierkorb"

const (
	// trashLibraryField picks the trash of one library, "" that of the music;
	// without it all show.
	trashLibraryField = "bibliothek"
	trashReasonField  = "grund"
)

type trashData struct {
	history.TrashList
	Items        []trashItem
	Libraries    []trashChoice // none with one library
	Reasons      []trashChoice
	Filtered     bool   // one reason is picked
	Self         string // to load the page anew
	Newer, Older string
}

// trashItem is a row with what the history shows of its change.
type trashItem struct {
	history.TrashRow
	Row   historyRow
	Cause *historyRow // the change its Why speaks of, or nil
}

// trashChoice is a filter: a library, or a reason with its number of rows.
type trashChoice struct {
	Library string
	Reason  history.TrashReason // "" for all
	Count   int
	Link    string
	On      bool
}

func (s *server) trashRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+trashPath, s.trashPage)
}

// trashPage lists what lies in the trashes and why; putting back is the undo
// of the history.
func (s *server) trashPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := strconv.Atoi(query.Get(pageField))
	if err != nil || page < 1 || page > math.MaxInt32 {
		page = 1
	}
	filter := history.TrashFilter{Reason: history.TrashReason(query.Get(trashReasonField))}
	if query.Has(trashLibraryField) {
		library := query.Get(trashLibraryField)
		filter.Library = &library
	}

	list, err := s.history.Trash(filter, page)
	if err != nil {
		s.fail(w, err)
		return
	}
	data := trashData{TrashList: list, Filtered: filter.Reason != "", Self: trashLink(query)}
	if data.Items, err = s.trashItems(list.Rows); err != nil {
		s.fail(w, err)
		return
	}
	data.Libraries = libraryChoices(query, list.Libraries)
	data.Reasons = reasonChoices(query, list)

	page = list.Page
	at := func(page int) string {
		query.Set(pageField, strconv.Itoa(page))
		return trashLink(query)
	}
	if page > 1 {
		data.Newer = at(page - 1)
	}
	if list.More {
		data.Older = at(page + 1)
	}
	s.render(w, r, "papierkorb", "trash.title", data)
}

func (s *server) trashItems(rows []history.TrashRow) ([]trashItem, error) {
	lines := make([]history.Line, len(rows))
	for i, row := range rows {
		lines[i] = row.Line
	}
	shown, err := s.rows(lines)
	if err != nil {
		return nil, err
	}

	out := make([]trashItem, len(rows))
	for i, row := range rows {
		out[i] = trashItem{TrashRow: row, Row: shown[i]}
		if out[i].Cause, err = s.rowOf(row.Other); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func trashLink(query url.Values) string {
	if len(query) == 0 {
		return trashPath
	}
	return trashPath + "?" + query.Encode()
}

// withField is the list with one field set, or unset for nil, from its first page.
func withField(query url.Values, field string, value *string) string {
	out := url.Values{}
	for name, values := range query {
		if name != field && name != pageField {
			out[name] = values
		}
	}
	if value != nil {
		out.Set(field, *value)
	}
	return trashLink(out)
}

func libraryChoices(query url.Values, libraries []string) []trashChoice {
	if len(libraries) < 2 {
		return nil
	}
	all := !query.Has(trashLibraryField)
	out := []trashChoice{{Library: "*", Link: withField(query, trashLibraryField, nil), On: all}}
	for _, name := range libraries {
		on := !all && query.Get(trashLibraryField) == name
		out = append(out, trashChoice{Library: name, Link: withField(query, trashLibraryField, &name), On: on})
	}
	return out
}

// reasonChoices are the reasons there are rows of, and the one picked.
func reasonChoices(query url.Values, list history.TrashList) []trashChoice {
	picked := history.TrashReason(query.Get(trashReasonField))
	out := []trashChoice{{Count: list.Total, Link: withField(query, trashReasonField, nil), On: picked == ""}}
	for _, reason := range slices.DeleteFunc(slices.Clone(history.TrashReasons), func(one history.TrashReason) bool {
		return list.Reasons[one] == 0 && one != picked
	}) {
		value := string(reason)
		out = append(out, trashChoice{Reason: reason, Count: list.Reasons[reason], Link: withField(query, trashReasonField, &value), On: reason == picked})
	}
	return out
}

// Music says whether a choice or bin is that of the music.
func (c trashChoice) Music() bool { return c.Library == model.MusicLibrary }
