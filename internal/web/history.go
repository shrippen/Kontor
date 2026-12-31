package web

import (
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/history"
)

// historyPath is the address of the list of changes.
const historyPath = "/verlauf"

const (
	// ofRunField and ofLibraryField pick one run for the list, ofBackField what
	// took it back.
	ofRunField     = "durchgang"
	ofLibraryField = "bibliothek"
	ofBackField    = "zurueck"
	pageField      = "seite"

	// The filter of the list; its text is in searchField.
	sortField  = "art"
	standField = "zustand"

	// fromField names the page a question was asked from, if it leads back there.
	fromField = "von"
	fromInbox = "eingang"
)

// historyData is the list of changes: one page of it.
type historyData struct {
	Days []historyDay
	Of   *historyRow // the run listed alone, by one of its changes, or nil

	Newer, Older string // addresses of the pages beside this one, or ""
	ReadOnly     bool   // nothing can be taken back now

	Filter model.ChangeFilter
	Lines  int // on this page
}

// Sorts and Stands are what the filter offers.
func (historyData) Sorts() []model.ChangeSort   { return model.ChangeSorts }
func (historyData) Stands() []model.ChangeStand { return model.ChangeStands }

// filterOf is the filter an address asks for; what no list offers is left out.
func filterOf(query url.Values) model.ChangeFilter {
	out := model.ChangeFilter{Text: strings.TrimSpace(query.Get("q"))}
	if sort := model.ChangeSort(query.Get(sortField)); slices.Contains(model.ChangeSorts, sort) {
		out.Sort = sort
	}
	if stand := model.ChangeStand(query.Get(standField)); slices.Contains(model.ChangeStands, stand) {
		out.Stand = stand
	}
	return out
}

// changeData is the page of one change; Ask is what it asks about, or nil.
type changeData struct {
	historyRow
	Digest digest
	Ask    *question
	Run    backData    // the run it was made in
	Cause  *historyRow // the change its Why speaks of, or nil

	ReadOnly bool // nothing can be taken back now
}

// Awaits says whether something of the list waits or runs.
func (d historyData) Awaits() bool {
	return slices.ContainsFunc(d.Days, func(day historyDay) bool { return slices.ContainsFunc(day.Rows, historyRow.awaits) })
}

// Awaits says whether the page of a change changes by itself.
func (d changeData) Awaits() bool { return d.awaits() }

// pageNumber is the page an address asks for, 1 where it names none or
// one no list can have.
func pageNumber(query url.Values) int {
	page, err := strconv.Atoi(query.Get(pageField))
	if err != nil || page < 1 || page > math.MaxInt32 {
		return 1
	}
	return page
}

// historyPage lists the changes, latest first (A-02), those the filter fits,
// or those of one run.
func (s *server) historyPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page := pageNumber(query)
	run, _ := strconv.ParseInt(query.Get(ofRunField), 10, 64)
	of := model.Batch{Library: query.Get(ofLibraryField), Run: run, Back: query.Has(ofBackField)}

	filter := filterOf(query)
	list := func(page int) ([]history.Line, bool, error) { return s.History.Page(filter, page) }
	if run > 0 {
		filter = model.ChangeFilter{}
		list = func(page int) ([]history.Line, bool, error) { return s.History.PageOf(of, page) }
	}
	lines, more, err := list(page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.rows(lines)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	data := historyData{Days: days(rows), ReadOnly: !s.History.Writes(), Filter: filter, Lines: len(rows)}
	if run > 0 && len(rows) > 0 {
		data.Of = &rows[0]
	}
	last := page
	if more {
		last++
	}
	data.Newer, data.Older = beside(page, 1, last, func(page int) string {
		query.Set(pageField, strconv.Itoa(page))
		return historyPath + "?" + query.Encode()
	})
	s.render(w, r, "verlauf", "nav.history", data)
}

// runLink is the list of the changes of a run alone.
func runLink(run history.Run) string {
	query := url.Values{ofRunField: {strconv.FormatInt(run.Run, 10)}, ofLibraryField: {run.Library}}
	if run.Back {
		query.Set(ofBackField, "1")
	}
	return historyPath + "?" + query.Encode()
}

// daysOf lists the changes of an album.
func (s *server) daysOf(folder string) ([]historyDay, error) {
	lines, err := s.History.Of(folder)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows(lines)
	return days(rows), err
}

// runOf is what of a run of a library can be taken back at once.
func (s *server) runOf(library string, run int64) (backData, error) {
	if library == model.MusicLibrary {
		return s.musicBack(run)
	}
	return s.backOf(library, run)
}

func (s *server) changePage(w http.ResponseWriter, r *http.Request) {
	id, ok := changeID(w, r)
	if !ok {
		return
	}
	row, err := s.rowOf(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := changeData{historyRow: *row, Digest: digestOf(row.Change, row.View), ReadOnly: !s.History.Writes()}
	if data.Run, err = s.runOf(row.Library, row.Change.Run); err != nil {
		s.fail(w, r, err)
		return
	}
	if row.Other != 0 {
		if data.Cause, err = s.rowOf(row.Other); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "aenderung", "nav.history", data)
}

// rowOf is one change as the list shows it; nil for 0, no change.
func (s *server) rowOf(id int64) (*historyRow, error) {
	if id == 0 {
		return nil, nil
	}
	entry, err := s.History.Entry(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.rows([]history.Line{{Entry: entry}})
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// showQuestion asks whether to take a change back: what would go where, what
// is in the way, and folded all that the change did.
func (s *server) showQuestion(w http.ResponseWriter, r *http.Request, action history.Action) {
	id, ok := changeID(w, r)
	if !ok {
		return
	}
	row, err := s.rowOf(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if row.Action != action {
		refuse(w, r, http.StatusConflict, history.ErrNotNow)
		return
	}

	here := changePath(id)
	ask := question{Title: say{Key: "history.confirm." + string(action), Args: []any{row}}, Text: joined{say{Key: "history.ask." + string(action)}},
		Warn: noted(row.Change), Action: r.URL.EscapedPath(), Leave: here, Yes: "history.yes." + string(action), Safe: "history.safe"}
	if row.Library != model.MusicLibrary {
		ask.Text = joined{libraryName(row.Library), ask.Text}
	}
	if action == history.ActionRetry {
		ask.Warn = append(ask.Warn, say{Key: "history.stuck.most"})
	}
	if leftAuto(row.Change) {
		ask.Warn = append(ask.Warn, say{Key: "confirm.lane.auto"})
	}
	if action == history.ActionUndo {
		newer, err := s.History.Newer(row.Entry)
		if err == nil {
			ask.Newer, err = s.rowOf(newer)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if r.PostFormValue(fromField) == fromInbox {
		ask.Leave, ask.Fields = inboxPath, []formValue{{Name: fromField, Value: fromInbox}}
	}
	data := changeData{historyRow: *row, Digest: askedDigest(row.Change, row.View), Ask: &ask}
	s.render(w, r, "aenderung", "nav.history", data)
}

// leftAuto says whether a change moved a book from auto to preview: taken back,
// it lies in auto again, where a sure one goes in by itself.
func leftAuto(c model.Change) bool {
	return c.Library != model.MusicLibrary && slices.ContainsFunc(c.Steps, func(step model.Step) bool {
		return model.WithinInbox(step.From.Root, step.To.Root) &&
			strings.HasPrefix(step.From.Rel, model.LaneAuto+"/") && strings.HasPrefix(step.To.Rel, model.LanePreview+"/")
	})
}

// noted is why a change failed or got stuck, as a warning.
func noted(c model.Change) []said {
	if c.Note == "" {
		return nil
	}
	return []said{say{Key: "history.note", Args: []any{noteSaid(c.Note)}}}
}

// changePath is the address of the page of a change.
func changePath(id int64) string { return historyPath + "/" + strconv.FormatInt(id, 10) }

func (s *server) undo(w http.ResponseWriter, r *http.Request) {
	s.askChange(w, r, history.ActionUndo, s.History.AskUndo)
}

// retry goes on taking back a stuck change.
func (s *server) retry(w http.ResponseWriter, r *http.Request) {
	s.askChange(w, r, history.ActionRetry, s.History.AskRetry)
}

// askChange shows the page that asks about the action; only its form, sent
// with confirm, queues it.
func (s *server) askChange(w http.ResponseWriter, r *http.Request, action history.Action, ask func(int64) error) {
	if !readForm(w, r, formLimit) {
		return
	}
	if r.PostFormValue(confirmField) != confirmed {
		s.showQuestion(w, r, action)
		return
	}
	id, ok := changeID(w, r)
	if !ok {
		return
	}
	back := changePath(id)
	if r.PostFormValue(fromField) == fromInbox {
		back = inboxPath
	}
	s.goOn(w, r, back, ask(id))
}

// changeID reads the number in the address; anything else is no change.
func changeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w, r)
		return 0, false
	}
	return id, true
}
