package repos

import (
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// What lies in an inbox folder follows from the changes that touched it,
// the newest first; the first that says something decides:
//
//	import, files left in the inbox (as before O-7)  its state: "stored"
//	import that cleared the folder, or a trash        new: another album
//	moved here by hand                                new: to be imported
//	import failed or taken back                       its state
//	move of a book within the inbox taken back        as before the move
//	other undo that brought files back                as before the change it
//	                                                  took back, never new
//
// Before all of them comes a change that is not over (running, being taken
// back, stuck), also an older one: its files may lie here still.

// event is one change that touched an inbox folder.
type event struct {
	id      int64
	library string
	kind    model.ChangeKind
	state   model.ChangeState
	undoes  int64
	undone  model.ChangeKind // the kind of the change it takes back
	in      bool             // it put a file into the folder
	out     bool             // it took or takes a file from the folder
	via     model.Root       // of in: where the file came from
	owner   bool             // the owner asked for it
	created int64            // when it was made, s since 1970
	ended   int64            // when it was over, 0 if not known
	cleared bool             // of a plan: what it copies from the folder it also takes out, see events
	trash   bool             // it moved a file of the folder to the trash
}

// happened says whether the change did something that still holds or may:
// a plan, and what failed or was taken back, did not, except for an import,
// which then waits for the owner.
func (e event) happened() bool {
	switch e.state {
	case model.StatePlanned:
		return false
	case model.StateUndone, model.StateFailed:
		return e.kind == model.ChangeImport
	}
	return true
}

// movedBack says whether the change took a move of a book within the inbox back into
// the folder. Music waits for the owner then, as after any undo.
func (e event) movedBack() bool {
	return e.library != model.MusicLibrary && e.kind == model.ChangeUndo && e.in && model.WithinInbox(e.via, model.RootInbox)
}

// decide returns the change that says what lies in the folder, and its
// state, or 0 when that is a new album. events are the newest first.
func decide(events []event) (id int64, state model.ChangeState) {
	if i := slices.IndexFunc(events, func(e event) bool { return e.state.Open() }); i >= 0 {
		return events[i].id, events[i].state
	}

	before := int64(math.MaxInt64)
	var returned int64
	for _, e := range events {
		if e.id >= before || !e.happened() {
			continue
		}
		switch {
		case e.kind == model.ChangeImport && !(e.state == model.StateApplied && e.trash):
			return e.id, e.state
		case e.kind == model.ChangeUndo && e.in && e.undone == model.ChangeImport:
			return e.undoes, model.StateUndone
		case e.movedBack():
			before = e.undoes // a move taken back says nothing
			continue
		case e.kind == model.ChangeUndo && e.in:
			returned = max(returned, e.id)
			before = e.undoes
			continue
		}
		break
	}
	return returned, stateOf(returned)
}

// stateOf is the state of a folder that is new but for an undo that
// brought it back: it waits for the owner like an import taken back.
func stateOf(returned int64) model.ChangeState {
	if returned == 0 {
		return ""
	}
	return model.StateUndone
}

// Tried returns the import, or the change that is not over, that holds an
// inbox folder and its state, or 0 when what lies there is new. An import
// taken back holds it, so the owner's undo stands; so does the undo of a
// trash or a move (its number, "undone").
func (r *Changes) Tried(folder string) (id int64, state model.ChangeState, err error) {
	events, err := r.events([]string{folder})
	if err != nil {
		return 0, "", err
	}
	id, state = decide(events[folder])
	return id, state, nil
}

// Left says what took an inbox folder away, and for an import which. Only a
// change numbered from or above counts: an older one took another folder of
// the name. from 0 means no number is known.
func (r *Changes) Left(folder string, from int64) (model.Left, int64, error) {
	events, err := r.events([]string{folder})
	if err != nil {
		return "", 0, err
	}

	// The newest change that took files decides.
	for _, e := range events[folder] {
		if !e.out || !e.happened() {
			continue
		}
		switch {
		case from == 0 || e.id < from:
		case e.kind == model.ChangeImport && e.state == model.StateApplied:
			return model.LeftStored, e.id, nil
		case e.kind != model.ChangeImport && e.trash:
			return model.LeftTrashed, 0, nil
		}
		break
	}
	return model.LeftGone, 0, nil
}

// Anew says whether what a search found in an inbox folder came after a change
// numbered from or above had emptied it. from 0 means no number is known.
func (r *Changes) Anew(folder string, from int64, searched time.Time) (bool, error) {
	if from == 0 {
		return false, nil
	}
	events, err := r.events([]string{folder})
	return slices.ContainsFunc(events[folder], func(e event) bool {
		return e.id >= from && e.trash && e.state == model.StateApplied && e.ended != 0 && e.ended < searched.Unix()
	}), err
}

// TriedStates is the state Tried gives, for many folders in one query; a
// folder with a new album is missing.
func (r *Changes) TriedStates(folders []string) (map[string]model.ChangeState, error) {
	events, err := r.events(folders)
	if err != nil {
		return nil, err
	}
	out := map[string]model.ChangeState{}
	for folder, list := range events {
		if id, state := decide(list); id != 0 {
			out[folder] = state
		}
	}
	return out, nil
}

// events returns the changes that touched each folder, the newest first.
// "0" follows "/", so the indexes steps_from and steps_to answer it:
//
//	"a/One/" < "a/One/01.flac" < "a/One0"
func (r *Changes) events(folders []string) (map[string][]event, error) {
	names, err := hexNames(folders)
	if err != nil {
		return nil, err
	}
	// plan.Clear gives each copy from the inbox a move of its own into the trash, so
	// a preview with fewer such moves than copies is not cleared (plan.Cleared).
	// Comparing the places themselves made a full inbox slow.
	return grouped(r.db, `WITH asked(folder) AS (`+namesAsked+`)
		SELECT t.folder, c.id, c.library, c.kind, c.state, ifnull(c.undoes, 0), ifnull(u.kind, ''), max(t.came), max(t.trash),
			min(t.came) = 0, c.origin = ?, c.created, c.ended, sum(t.copy) <= sum(t.trash), max(t.via)
		FROM (
			SELECT f.folder, s.change_id AS id, 0 AS came, s.kind = ? AND s.to_root = ? AS trash, s.kind = ? AS copy, '' AS via
			FROM asked f CROSS JOIN steps s
			WHERE s.from_root = ? AND s.from_rel > f.folder || '/' AND s.from_rel < f.folder || '0'
			UNION ALL
			SELECT f.folder, s.change_id, 1, 0, 0, s.from_root
			FROM asked f CROSS JOIN steps s
			WHERE s.to_root = ? AND s.to_rel > f.folder || '/' AND s.to_rel < f.folder || '0'
		) t JOIN changes c ON c.id = t.id LEFT JOIN changes u ON u.id = c.undoes
		GROUP BY t.folder, c.id ORDER BY c.id DESC`, []any{names, model.OriginOwner,
		model.StepMove, model.RootTrash, model.StepCopy, model.RootInbox, model.RootInbox}, func(row scanner) (string, event, error) {
		var folder string
		var e event
		err := row.Scan(&folder, &e.id, &e.library, &e.kind, &e.state, &e.undoes, &e.undone, &e.in, &e.trash, &e.out, &e.owner, &e.created, &e.ended, &e.cleared, &e.via)
		return folder, e, err
	})
}

// Taken counts for each folder the changes that took files out of it: an
// import, a split, a move, the trash. A folder without one is missing.
func (r *Changes) Taken(folders []string) (map[string]int, error) {
	events, err := r.events(folders)
	if err != nil {
		return nil, err
	}

	out := map[string]int{}
	for folder, list := range events {
		for _, e := range list {
			// What is only planned, or failed, or was taken back took nothing.
			if e.out && e.state != model.StatePlanned && e.state != model.StateFailed && e.state != model.StateUndone {
				out[folder]++
			}
		}
	}
	return out, nil
}

// InboxBusy returns a change of another library that is not over and touched
// an inbox folder this one touches too, or 0. Those of the own library are
// repaired before.
func (r *Changes) InboxBusy(change model.Change) (id int64, state model.ChangeState, err error) {
	var folders []string
	for _, step := range change.Steps {
		for _, place := range []model.Place{step.From, step.To} {
			if place.Root == model.RootInbox && !slices.Contains(folders, path.Dir(place.Rel)) {
				folders = append(folders, path.Dir(place.Rel))
			}
		}
	}
	if len(folders) == 0 {
		return 0, "", nil
	}

	events, err := r.events(folders)
	if err != nil {
		return 0, "", err
	}
	for _, folder := range folders {
		for _, e := range events[folder] {
			if e.library != r.library && e.state.Open() {
				return e.id, e.state, nil
			}
		}
	}
	return 0, "", nil
}

// Planned returns the newest import of the owner from an inbox folder into
// this library that is only planned, or 0. What the automatic import left
// planned does not count, nor does a preview from before the folder's files
// came or went.
func (r *Changes) Planned(folder string) (int64, error) {
	events, err := r.events([]string{folder})
	if err != nil {
		return 0, err
	}
	return r.plannedOf(events[folder]).id, nil
}

// plannedOf is Planned for the events of one folder, the newest first; the zero
// event for none.
func (r *Changes) plannedOf(events []event) event {
	for _, e := range events {
		if e.happened() {
			break
		}
		if e.library == r.library && e.kind == model.ChangeImport && e.state == model.StatePlanned && e.owner && e.out {
			return e
		}
	}
	return event{}
}

// Previews is TriedStates and, for each folder that has one, what counts of the
// preview Planned gives, in one query however many folders there are.
func (r *Changes) Previews(folders []string) (states map[string]model.ChangeState, previews map[string]model.Preview, err error) {
	events, err := r.events(folders)
	if err != nil {
		return nil, nil, err
	}
	states, previews = map[string]model.ChangeState{}, map[string]model.Preview{}
	for folder, list := range events {
		if id, state := decide(list); id != 0 {
			states[folder] = state
		}
		if e := r.plannedOf(list); e.id != 0 {
			previews[folder] = model.Preview{ID: e.id, Created: time.Unix(e.created, 0), Cleared: e.cleared}
		}
	}
	return states, previews, nil
}

// Imported returns the other imports, into any library and without their
// steps, that took a file of this import from the inbox, still stand or may,
// and hold its folder (Tried). One that began after this import was planned
// counts always: a preview older than that must not bring the album in again.
func (r *Changes) Imported(change model.Change) ([]model.Change, error) {
	holds, _, err := r.Tried(change.Source())
	if err != nil {
		return nil, err
	}
	args := []any{model.RootInbox, change.ID, model.RootInbox, change.ID, change.ID, holds, model.ChangeImport, model.StateApplied}
	for _, state := range model.OpenStates {
		args = append(args, state)
	}
	return collect(r.db, "SELECT "+changeCols+` FROM changes
		WHERE id IN (SELECT change_id FROM steps WHERE from_root = ?
			AND from_rel IN (SELECT from_rel FROM steps WHERE change_id = ? AND from_root = ?))
		AND id <> ? AND (id > ? OR id = ?) AND kind = ? AND state IN (?`+strings.Repeat(", ?", len(model.OpenStates))+`)
		ORDER BY folder`, args, scanChange)
}
