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
	return keyed(r.db, "SELECT library, count(*) FROM books GROUP BY library", nil, pair[string, int])
}

// Waiting returns the folders of the inbox that wait, albums and books.
func (r *Health) Waiting() ([]string, error) {
	return collect(r.db, "SELECT folder FROM matches UNION SELECT folder FROM waiting_books WHERE gone = 0", nil, single[string])
}

// ChangeCount is how many changes of all libraries are of a kind and state.
type ChangeCount struct {
	Kind  model.ChangeKind
	State model.ChangeState
	Count int
}

// ChangeCounts counts the changes by kind and state.
func (r *Health) ChangeCounts() ([]ChangeCount, error) {
	return collect(r.db, "SELECT kind, state, count(*) FROM changes GROUP BY kind, state ORDER BY kind, state",
		nil, func(row scanner) (ChangeCount, error) {
			var c ChangeCount
			err := row.Scan(&c.Kind, &c.State, &c.Count)
			return c, err
		})
}

// BrokenChange is a change that did not go through.
type BrokenChange struct {
	Kind  model.ChangeKind
	State model.ChangeState
	Note  string    // free text: never to be shown in the report
	When  time.Time // when it failed; else when it was previewed
}

// failedAt is when a change failed. Only that state has an end of its own to
// tell: a stuck one may still have that of its apply.
const failedAt = "coalesce(nullif(iif(state = 'failed', ended, 0), 0), created)"

// BrokenChanges are those that failed since then, and all that are not over
// because something went wrong: one cut short has StateCut.
func (r *Health) BrokenChanges(since time.Time) ([]BrokenChange, error) {
	return collect(r.db, `SELECT kind, state, note, `+failedAt+` AS at FROM changes
		WHERE state IN (?, ?) OR state = ? AND `+failedAt+` >= ? OR state = ? AND note = ? ORDER BY at`,
		[]any{model.StateStuck, model.StateReverting, model.StateFailed, since.Unix(), model.StateRunning, cutNote}, func(row scanner) (BrokenChange, error) {
			var c BrokenChange
			var at int64
			if err := row.Scan(&c.Kind, &c.State, &c.Note, &at); err != nil {
				return c, err
			}
			c.When = time.Unix(at, 0)
			if c.State == model.StateRunning {
				c.State = model.StateCut
			}
			return c, nil
		})
}
