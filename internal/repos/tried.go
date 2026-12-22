package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
)

// What lies in an inbox folder follows from the changes that touched it,
// the newest first; the first that says something decides:
//
//	import, files left in the inbox (as before O-7)  its state: "stored"
//	import that cleared the folder, or a trash        new: another album
//	moved here by hand                                new: to be imported
//	import failed or taken back                       its state
//	undo that brought files back                      as before the change it
//	                                                  took back, never new
//
// Before all of them comes a change that is not over (running, being taken
// back, stuck), also an older one: its files may lie here still.

// event is one change that touched an inbox folder.
type event struct {
	id     int64
	kind   model.ChangeKind
	state  model.ChangeState
	undoes int64
	undone model.ChangeKind // the kind of the change it takes back
	in     bool             // it put a file into the folder
	trash  bool             // it moved a file of the folder to the trash
}

// open says whether the change is not over.
func (e event) open() bool {
	return e.state == model.StateRunning || e.state == model.StateReverting || e.state == model.StateStuck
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

// decide returns the change that says what lies in the folder, and its
// state, or 0 when that is a new album. events are the newest first.
func decide(events []event) (id int64, state model.ChangeState) {
	if i := slices.IndexFunc(events, event.open); i >= 0 {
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
	names, err := json.Marshal(folders)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`SELECT t.folder, c.id, c.kind, c.state, ifnull(c.undoes, 0), ifnull(u.kind, ''), max(t.came), max(t.trash)
		FROM (
			SELECT f.value AS folder, s.change_id AS id, 0 AS came, s.kind = ? AND s.to_root = ? AS trash
			FROM json_each(?) f CROSS JOIN steps s
			WHERE s.from_root = ? AND s.from_rel > f.value || '/' AND s.from_rel < f.value || '0'
			UNION ALL
			SELECT f.value, s.change_id, 1, 0
			FROM json_each(?) f CROSS JOIN steps s
			WHERE s.to_root = ? AND s.to_rel > f.value || '/' AND s.to_rel < f.value || '0'
		) t JOIN changes c ON c.id = t.id LEFT JOIN changes u ON u.id = c.undoes
		GROUP BY t.folder, c.id ORDER BY c.id DESC`,
		model.StepMove, model.RootTrash, string(names), model.RootInbox, string(names), model.RootInbox)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]event{}
	for rows.Next() {
		var folder string
		var e event
		if err := rows.Scan(&folder, &e.id, &e.kind, &e.state, &e.undoes, &e.undone, &e.in, &e.trash); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], e)
	}
	return out, rows.Err()
}

// Planned returns the newest import of the owner from an inbox folder that
// is only planned, or 0. What the automatic import left planned does not
// count, nor does a preview from before the folder's files came or went.
func (r *Changes) Planned(folder string) (int64, error) {
	events, err := r.events([]string{folder})
	if err != nil {
		return 0, err
	}
	var last int64
	for _, e := range events[folder] {
		if e.happened() {
			last = e.id
			break
		}
	}

	var id int64
	err = r.db.QueryRow(`SELECT c.id FROM changes c WHERE c.kind = ? AND c.state = ? AND c.origin = ? AND c.id > ?
		AND c.id IN (SELECT s.change_id FROM steps s WHERE s.from_root = ? AND s.from_rel > ? || '/' AND s.from_rel < ? || '0')
		ORDER BY c.id DESC LIMIT 1`,
		model.ChangeImport, model.StatePlanned, model.OriginOwner, last, model.RootInbox, folder, folder).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// Imported returns the library folders of the other imports that took a
// file of this import from the inbox, still stand or may, and hold its
// folder (Tried). One that began after this import was planned counts
// always: a preview older than that must not bring the album in again.
func (r *Changes) Imported(change model.Change) ([]string, error) {
	holds, _, err := r.Tried(source(change))
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`SELECT DISTINCT c.folder FROM changes c JOIN steps s ON s.change_id = c.id
		WHERE c.id <> ? AND (c.id > ? OR c.id = ?) AND c.kind = ? AND c.state IN (?, ?, ?, ?) AND s.from_root = ?
		AND s.from_rel IN (SELECT from_rel FROM steps WHERE change_id = ? AND from_root = ?)
		ORDER BY c.folder`,
		change.ID, change.ID, holds, model.ChangeImport, model.StateRunning, model.StateReverting, model.StateApplied, model.StateStuck, model.RootInbox,
		change.ID, model.RootInbox)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out = append(out, folder)
	}
	return out, rows.Err()
}

// source is the inbox folder an import takes its files from: the one all
// of them lie below, e.g. "auto/Fog" for CD1 and CD2 in it.
func source(change model.Change) string {
	out := ""
	for _, step := range change.Steps {
		if step.From.Root != model.RootInbox {
			continue
		}
		if out == "" {
			out = path.Dir(step.From.Rel)
		}
		for out != "." && !strings.HasPrefix(step.From.Rel, out+"/") {
			out = path.Dir(out)
		}
	}
	return out
}
