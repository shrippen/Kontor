package web

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
)

// What the API may change, with a token that may write: import exactly the
// preview it was shown, and take a change back.
//
//	inbox ─► preview 7 ─► POST …/previews/7/confirm ─► queued, if 7 is still the
//	                                                   newest and the folder as it was

type apiTag struct {
	Name string `json:"name"`
	Was  string `json:"was"`
	Will string `json:"will"`
}

type apiStep struct {
	Kind string   `json:"kind"`
	From string   `json:"from"`
	To   string   `json:"to"`
	Tags []apiTag `json:"tags"`
	// DropsImages says the copy loses the pictures embedded in it.
	DropsImages bool `json:"drops_images"`
}

type apiPreview struct {
	ID       int64    `json:"id"`
	Folder   string   `json:"folder"`
	Album    string   `json:"album"`
	Replaces string   `json:"replaces"`
	Joins    string   `json:"joins"`
	Stale    bool     `json:"stale"`
	Warnings []string `json:"warnings"`
	// Originals are the files that go from the inbox to the trash.
	Originals int       `json:"originals"`
	Queued    bool      `json:"queued"`
	Steps     []apiStep `json:"steps"`
}

// errNoPreview means the number is not that of the newest preview of a folder
// in the inbox: it was made anew, stored or never there.
var errNoPreview = model.NotFound("not the newest preview of a waiting album")

// errOfRun means the change was made with others, which the history of the API
// shows as one.
var errOfRun = model.Unavailable("part of a run over many; take it back on the page of the history")

// apiID reads the number in the path; it answers a wrong one itself.
func apiID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		apiError(w, http.StatusBadRequest, "need a number in the address")
		return 0, false
	}
	return id, true
}

// errToAuto means the book would lie in auto again (leftAuto).
var errToAuto = model.Unavailable("the book would go back to auto, where Kontor may store it by itself; take it back on the page of the history")

// errHeld means the job would do nothing: the library is not there, or nobody
// has looked at it since the start.
var errHeld = model.Unavailable("the library cannot be written just now; the page of the inbox says why")

// waitingFor finds the folder of the inbox whose newest preview this is.
func (s *server) waitingFor(id int64) (inbox.Result, error) {
	results, err := s.inbox.Results()
	if err != nil {
		return inbox.Result{}, err
	}
	i := slices.IndexFunc(results, func(r inbox.Result) bool { return r.PlanID == id })
	if i < 0 {
		return inbox.Result{}, errNoPreview
	}
	return results[i], nil
}

func (s *server) apiPreview(w http.ResponseWriter, r *http.Request) {
	id, ok := apiID(w, r)
	if !ok {
		return
	}
	found, err := s.waitingFor(id)
	if err != nil {
		apiFail(w, err)
		return
	}
	apiAnswer(w, http.StatusOK, apiPreview{ID: id, Folder: found.Folder, Album: found.Album, Replaces: found.Replaces, Joins: found.Joins,
		Stale: found.Stale, Warnings: warningsOf(found), Originals: found.Originals, Queued: found.Queued, Steps: stepsOf(found.Plan)})
}

// warningsOf are what the page warns of beside the folder.
func warningsOf(r inbox.Result) []string {
	out := []string{}
	for _, one := range (inboxRow{Music: &r}).shown() {
		out = append(out, string(one))
	}
	return out
}

func stepsOf(views []change.StepView) []apiStep {
	out := make([]apiStep, len(views))
	for i, view := range views {
		out[i] = apiStep{Kind: string(view.Kind), From: view.From, To: view.To, Tags: []apiTag{}, DropsImages: view.DropsImages}
		for _, tag := range view.Tags {
			out[i].Tags = append(out[i].Tags, apiTag{Name: tag.Name, Was: tag.Was, Will: tag.Will})
		}
	}
	return out
}

// apiConfirm is the button "store" of the inbox for the preview of this number.
func (s *server) apiConfirm(w http.ResponseWriter, r *http.Request) {
	id, ok := apiID(w, r)
	if !ok {
		return
	}
	apiQueued(w, s.confirm(id))
}

func (s *server) confirm(id int64) error {
	// The inbox names no preview then, which would read as a wrong number.
	if !s.inbox.Writes() {
		return inbox.ErrReadOnly
	}
	found, err := s.waitingFor(id)
	if err != nil {
		return err
	}
	if err := confirmable(found); err != nil {
		return err
	}
	return s.inbox.AskStore(found.Folder, id)
}

// confirmable says why the page would offer no button for the preview.
func confirmable(found inbox.Result) error {
	switch {
	case found.Stale:
		return inbox.ErrNoPlan
	case found.Blocked == inbox.BlockHeld || found.Blocked == inbox.BlockUnchecked:
		return errHeld
	}
	return nil
}

// apiUndo takes one change back. Where the page would warn first it is
// refused: nobody reads a warning here.
func (s *server) apiUndo(w http.ResponseWriter, r *http.Request) {
	id, ok := apiID(w, r)
	if !ok {
		return
	}
	apiQueued(w, s.undoAlone(id))
}

func (s *server) undoAlone(id int64) error {
	entry, err := s.history.Entry(id)
	if err != nil {
		return err
	}
	if entry.Run != 0 {
		return errOfRun
	}
	if leftAuto(entry.Change) {
		return errToAuto
	}
	newer, err := s.history.Newer(entry)
	if err != nil {
		return err
	}
	if newer != 0 {
		return model.Unavailable(fmt.Sprintf("change %d is newer and should go back first", newer))
	}
	return s.history.AskUndo(id)
}

// apiQueued answers a request that a queue took, or why it did not.
func apiQueued(w http.ResponseWriter, err error) {
	if err != nil {
		apiFail(w, err)
		return
	}
	apiAnswer(w, http.StatusAccepted, struct {
		Queued bool `json:"queued"`
	}{true})
}
