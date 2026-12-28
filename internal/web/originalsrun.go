package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// Many originals at once, as books are put right (bookfix.go): tick, look at
// what would go, say yes once.

// runRefused are the reasons a run is refused for, by their texts
// originals.refused.<why>.
var runRefused = map[string]error{"running": books.ErrNotNow, "nonepicked": bookcare.ErrNonePicked, "readonly": books.ErrReadOnly, "full": jobs.ErrFull, "noneback": bookcare.ErrNoneBack}

// originalRow is an original that is ready, with what its tick sends.
type originalRow struct {
	books.Match
	Pick string
}

func originalRows(list []books.Match) (out []originalRow) {
	for _, one := range list {
		out = append(out, originalRow{one, pickOf(one)})
	}
	return out
}

// pickOf is what a tick sends of an original: encoded, as a name may hold any
// byte.
func pickOf(m books.Match) string {
	book := m.Books[0]
	return url.Values{nameField: {m.Name}, libraryField: {book.Library}, originalFolderField: {book.Folder}, fileSeenField: {m.Seen}}.Encode()
}

// picked reads the ticks; what no tick of the page sends is left out.
func pickedOriginals(values []string) (out []books.OriginalPick) {
	for _, value := range values {
		one, err := url.ParseQuery(value)
		if err != nil || one.Get(nameField) == "" {
			continue
		}
		book := books.BookAt{Library: one.Get(libraryField), Folder: one.Get(originalFolderField)}
		out = append(out, books.OriginalPick{Name: one.Get(nameField), Book: book, Seen: one.Get(fileSeenField)})
	}
	return out
}

// retireAll shows what of the ticked would go; only the form of that question,
// sent with confirm, queues the run.
func (s *server) retireAll(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, fixLimit) {
		return
	}
	picks := pickedOriginals(r.PostForm[pickField])
	if len(picks) > 0 && r.PostFormValue("confirm") != confirmed {
		ask, err := s.askOriginals(picks)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.render(w, r, "buchfrage", "nav.upkeep", ask)
		return
	}
	s.toRun(w, r, s.care.AskRetireAll(picks))
}

// askOriginals is the question before a run: it names all that goes, and its
// form holds no more than that.
func (s *server) askOriginals(picks []books.OriginalPick) (question, error) {
	can, left, err := s.books.Retirables(picks)
	if err != nil {
		return question{}, err
	}
	ask := question{Title: many("originals.many", len(can)), Text: joined{}, Action: originalsPath + "/auswahl", Leave: originalsPath}

	var size int64
	for _, one := range can {
		size += one.Size
		from := model.Place{Root: model.RootBackup, Rel: one.Name}.String()
		ask.Names = append(ask.Names, named{Name: one.Name, From: from, To: model.Place{Root: model.RootTrash}.String(),
			More: say{Key: "originals.many.into", Args: []any{one.Books[0].Folder}}})
		ask.Fields = append(ask.Fields, formValue{pickField, pickOf(one)})
	}
	for _, one := range left {
		from := model.Place{Root: model.RootBackup, Rel: one.Name}.String()
		ask.Stay = append(ask.Stay, named{Name: one.Name, From: from, More: say{Key: "originals.refused." + string(one.Why)}})
	}

	if len(can) == 0 {
		ask.Title = say{Key: "originals.many.none"}
	} else {
		ask.Text = joined{say{Key: "originals.many.sum", Args: []any{bytesSaid(size)}}}
		ask.Warn = []said{say{Key: "originals.many.copy"}, say{Key: "originals.many.stop"}}
		ask.Yes, ask.Risk, ask.Safe = "originals.yes", riskTrash, "originals.safe"
	}
	return ask, nil
}

// toRun leads back to the originals once a run is asked for, or was refused.
func (s *server) toRun(w http.ResponseWriter, r *http.Request, err error) {
	query := url.Values{}
	for why, known := range runRefused {
		if errors.Is(err, known) {
			query.Set(refusedField, why)
		}
	}
	if errors.Is(err, bookcare.ErrNonePicked) {
		query.Set(tickField, tickNone) // as the owner left them
	}
	if err != nil && !query.Has(refusedField) {
		s.fail(w, err)
		return
	}
	to := originalsPath
	if len(query) > 0 {
		to += "?" + query.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *server) stopRetiring(w http.ResponseWriter, r *http.Request) {
	s.care.StopRetiring()
	http.Redirect(w, r, originalsPath, http.StatusSeeOther)
}

// retireBack asks whether to bring back a run; only its form, sent with
// confirm, queues it. The history leads here too.
func (s *server) retireBack(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	run, err := strconv.ParseInt(r.PostFormValue(runField), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.PostFormValue("confirm") == confirmed {
		s.toRun(w, r, s.care.AskRetireBack(run))
		return
	}

	stand, err := s.care.RetiredIn(run)
	if err == nil && len(stand) == 0 {
		err = bookcare.ErrNoneBack
	}
	if err != nil {
		s.toRun(w, r, err)
		return
	}
	s.render(w, r, "buchfrage", "nav.upkeep", askRetireBack(run, stand))
}

// askRetireBack is the question about all of a run that is still in the trash.
func askRetireBack(run int64, stand []model.Change) question {
	ask := question{Title: say{Key: "care.back.title"}, Text: joined{say{Key: "care.back.count", Args: []any{len(stand)}}},
		Warn:   []said{say{Key: "originals.back.warn"}, say{Key: "originals.back.copy"}},
		Action: originalsPath + "/zuruecknehmen", Leave: originalsPath,
		Fields: []formValue{{runField, strconv.FormatInt(run, 10)}}, Yes: "care.back.yes", Safe: "history.safe"}
	for _, c := range stand {
		from := model.Place{Root: model.RootTrash}.String()
		ask.Names = append(ask.Names, named{Name: c.Title, Link: changePath(c.ID), From: from, To: c.Folder})
	}
	return ask
}

// skippedSaid is why a run left one original.
func skippedSaid(one bookcare.FixSkip) books.Refusal {
	return books.Refusal{Name: one.Folder, Why: books.RefuseWhy(one.Why), Err: one.Err}
}
