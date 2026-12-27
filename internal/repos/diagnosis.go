package repos

import (
	"time"

	"kontor/internal/model"
)

// What the diagnosis report reads: numbers and states, no name of anything.

// Schema is the number of migrations the database has.
func (r *Health) Schema() (version int, err error) {
	err = r.db.QueryRow("PRAGMA user_version").Scan(&version)
	return version, err
}

// Size is that of the database in bytes, without its log.
func (r *Health) Size() (bytes int64, err error) {
	err = r.db.QueryRow("SELECT page_count * page_size FROM pragma_page_count, pragma_page_size").Scan(&bytes)
	return bytes, err
}

// Albums counts the albums of the music and their tracks.
func (r *Health) Albums() (albums, tracks int, err error) {
	err = r.db.QueryRow("SELECT count(*), coalesce(sum(tracks), 0) FROM albums").Scan(&albums, &tracks)
	return albums, tracks, err
}

// Books counts the books of each library of audiobooks.
func (r *Health) Books() (map[string]int, error) {
	rows, err := r.db.Query("SELECT library, count(*) FROM books GROUP BY library")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var library string
		var n int
		if err := rows.Scan(&library, &n); err != nil {
			return nil, err
		}
		out[library] = n
	}
	return out, rows.Err()
}

// Waiting returns the folders of the inbox that wait, albums and books.
func (r *Health) Waiting() ([]string, error) {
	rows, err := r.db.Query("SELECT folder FROM matches UNION SELECT folder FROM waiting_books WHERE gone = 0")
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

// ChangeCount is how many changes of all libraries are of a kind and state.
type ChangeCount struct {
	Kind  model.ChangeKind
	State model.ChangeState
	Count int
}

// ChangeCounts counts the changes by kind and state.
func (r *Health) ChangeCounts() ([]ChangeCount, error) {
	rows, err := r.db.Query("SELECT kind, state, count(*) FROM changes GROUP BY kind, state ORDER BY kind, state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ChangeCount
	for rows.Next() {
		var c ChangeCount
		if err := rows.Scan(&c.Kind, &c.State, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// BrokenChange is a change that did not go through.
type BrokenChange struct {
	Kind    model.ChangeKind
	State   model.ChangeState
	Note    string // free text: never to be shown in the report
	Created time.Time
}

// BrokenChanges are those that failed since then, and all that are not over
// because something went wrong: one cut short has StateCut.
func (r *Health) BrokenChanges(since time.Time) ([]BrokenChange, error) {
	rows, err := r.db.Query(`SELECT kind, state, note, created FROM changes
		WHERE state IN (?, ?) OR state = ? AND created >= ? OR state = ? AND note = ? ORDER BY created`,
		model.StateStuck, model.StateReverting, model.StateFailed, since.Unix(), model.StateRunning, cutNote)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BrokenChange
	for rows.Next() {
		var c BrokenChange
		var created int64
		if err := rows.Scan(&c.Kind, &c.State, &c.Note, &created); err != nil {
			return nil, err
		}
		c.Created = time.Unix(created, 0)
		if c.State == model.StateRunning {
			c.State = model.StateCut
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
