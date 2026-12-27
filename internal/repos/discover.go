package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Discover holds what was suggested to the owner and what they put aside.
type Discover struct{ db *sql.DB }

// NewDiscover returns the store on d.
func NewDiscover(d *sql.DB) *Discover { return &Discover{db: d} }

// Tried is when a source was last asked for an artist, and whether it answered.
type Tried struct {
	At time.Time
	OK bool
}

// Tried returns the asks of one source, by artist.
func (r *Discover) Tried(source model.OutsideService) (map[string]Tried, error) {
	rows, err := r.db.Query("SELECT seed, tried, ok FROM discover_tried WHERE source = ?", source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]Tried{}
	for rows.Next() {
		var seed string
		var at int64
		var t Tried
		if err := rows.Scan(&seed, &at, &t.OK); err != nil {
			return nil, err
		}
		t.At = time.Unix(at, 0)
		out[seed] = t
	}
	return out, rows.Err()
}

// SetTried notes an ask.
func (r *Discover) SetTried(source model.OutsideService, seed string, t Tried) error {
	return setTried(r.db, source, seed, t)
}

func setTried(tx execer, source model.OutsideService, seed string, t Tried) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO discover_tried (source, seed, tried, ok) VALUES (?, ?, ?, ?)", source, seed, t.At.Unix(), t.OK)
	return err
}

// SetSimilar replaces what a source named for an artist, and notes the ask.
func (r *Discover) SetSimilar(source model.OutsideService, seed string, artists []model.Artist, at time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM discover_similar WHERE source = ? AND seed = ?", source, seed); err != nil {
			return err
		}
		for rank, a := range artists {
			if _, err := tx.Exec("INSERT INTO discover_similar (source, seed, rank, artist_id, name) VALUES (?, ?, ?, ?, ?)",
				source, seed, rank, a.ID, a.Name); err != nil {
				return err
			}
		}
		return setTried(tx, source, seed, Tried{At: at, OK: true})
	})
}

// Similar returns all stored answers.
func (r *Discover) Similar() ([]model.SimilarAnswer, error) {
	rows, err := r.db.Query("SELECT source, seed, artist_id, name FROM discover_similar ORDER BY source, seed, rank")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.SimilarAnswer
	var last string
	for rows.Next() {
		var source, seed string
		var a model.Artist
		if err := rows.Scan(&source, &seed, &a.ID, &a.Name); err != nil {
			return nil, err
		}
		if key := source + "/" + seed; key != last {
			out, last = append(out, model.SimilarAnswer{Seed: seed}), key
		}
		out[len(out)-1].Artists = append(out[len(out)-1].Artists, a)
	}
	return out, rows.Err()
}

// SetFound replaces the similar artists as worked out, the best first.
func (r *Discover) SetFound(found []model.Similar) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM discover_found"); err != nil {
			return err
		}
		for pos, f := range found {
			because, err := json.Marshal(f.Because)
			if err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO discover_found (pos, artist_id, name, because) VALUES (?, ?, ?, ?)",
				pos, f.Artist.ID, f.Artist.Name, string(because)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Found returns them.
func (r *Discover) Found() ([]model.Similar, error) {
	rows, err := r.db.Query("SELECT artist_id, name, because FROM discover_found ORDER BY pos")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Similar
	for rows.Next() {
		var f model.Similar
		var because string
		if err := rows.Scan(&f.Artist.ID, &f.Artist.Name, &because); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(because), &f.Because); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetPlays replaces how often each artist was heard, by the key of the name.
func (r *Discover) SetPlays(plays map[string]int) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM discover_plays"); err != nil {
			return err
		}
		for name, n := range plays {
			if _, err := tx.Exec("INSERT INTO discover_plays (name, plays) VALUES (?, ?)", name, n); err != nil {
				return err
			}
		}
		return nil
	})
}

// Plays returns them.
func (r *Discover) Plays() (map[string]int, error) {
	rows, err := r.db.Query("SELECT name, plays FROM discover_plays")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, rows.Err()
}

// SetTrouble notes why a source could not be asked, TroubleNone that it could.
func (r *Discover) SetTrouble(source model.OutsideService, trouble model.SourceTrouble) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO discover_sources (source, trouble) VALUES (?, ?)", source, trouble)
	return err
}

// Troubles returns the sources that were asked, each with its trouble.
func (r *Discover) Troubles() (map[model.OutsideService]model.SourceTrouble, error) {
	rows, err := r.db.Query("SELECT source, trouble FROM discover_sources")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[model.OutsideService]model.SourceTrouble{}
	for rows.Next() {
		var source model.OutsideService
		var trouble model.SourceTrouble
		if err := rows.Scan(&source, &trouble); err != nil {
			return nil, err
		}
		out[source] = trouble
	}
	return out, rows.Err()
}

// Hide puts a suggestion aside for good.
func (r *Discover) Hide(h model.Hidden) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO discover_hidden (kind, id, name) VALUES (?, ?, ?)", h.Kind, h.ID, h.Name)
	return err
}

// Show takes that back.
func (r *Discover) Show(h model.Hidden) error {
	_, err := r.db.Exec("DELETE FROM discover_hidden WHERE kind = ? AND id = ? AND name = ?", h.Kind, h.ID, h.Name)
	return err
}

// Hidden returns what was put aside, by name.
func (r *Discover) Hidden() ([]model.Hidden, error) {
	rows, err := r.db.Query("SELECT kind, id, name FROM discover_hidden ORDER BY kind, name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Hidden
	for rows.Next() {
		var h model.Hidden
		if err := rows.Scan(&h.Kind, &h.ID, &h.Name); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
