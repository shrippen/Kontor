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
	return keyed(r.db, "SELECT seed, tried, ok FROM discover_tried WHERE source = ?", []any{source}, func(row scanner) (string, Tried, error) {
		var seed string
		var at int64
		var t Tried
		if err := row.Scan(&seed, &at, &t.OK); err != nil {
			return seed, t, err
		}
		t.At = time.Unix(at, 0)
		return seed, t, nil
	})
}

// LastTried is when any source was last asked, the zero time if never.
func (r *Discover) LastTried() (time.Time, error) {
	var at int64
	if err := r.db.QueryRow("SELECT coalesce(max(tried), 0) FROM discover_tried").Scan(&at); err != nil || at == 0 {
		return time.Time{}, err
	}
	return time.Unix(at, 0), nil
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
	var out []model.SimilarAnswer
	var last string
	err := eachRow(r.db, "SELECT source, seed, artist_id, name FROM discover_similar ORDER BY source, seed, rank",
		nil, func(row scanner) error {
			var source, seed string
			var a model.Artist
			if err := row.Scan(&source, &seed, &a.ID, &a.Name); err != nil {
				return err
			}
			if key := source + "/" + seed; key != last {
				out, last = append(out, model.SimilarAnswer{Seed: seed}), key
			}
			out[len(out)-1].Artists = append(out[len(out)-1].Artists, a)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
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
	return collect(r.db, "SELECT artist_id, name, because FROM discover_found ORDER BY pos", nil, func(row scanner) (model.Similar, error) {
		var f model.Similar
		var because string
		if err := row.Scan(&f.Artist.ID, &f.Artist.Name, &because); err != nil {
			return f, err
		}
		if err := json.Unmarshal([]byte(because), &f.Because); err != nil {
			return f, err
		}
		return f, nil
	})
}

// SetPlays replaces how often each artist was heard, by the key of the name.
func (r *Discover) SetPlays(plays map[string]int) error {
	return replace(r.db, "DELETE FROM discover_plays", "INSERT INTO discover_plays (name, plays) VALUES (?, ?)", plays,
		func(n int) []any { return []any{n} })
}

// Plays returns them.
func (r *Discover) Plays() (map[string]int, error) {
	return keyed(r.db, "SELECT name, plays FROM discover_plays", nil, pair[string, int])
}

// SetTrouble notes why a source could not be asked, TroubleNone that it could.
func (r *Discover) SetTrouble(source model.OutsideService, trouble model.SourceTrouble) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO discover_sources (source, trouble) VALUES (?, ?)", source, trouble)
	return err
}

// Troubles returns the sources that were asked, each with its trouble.
func (r *Discover) Troubles() (map[model.OutsideService]model.SourceTrouble, error) {
	return keyed(r.db, "SELECT source, trouble FROM discover_sources", nil, pair[model.OutsideService, model.SourceTrouble])
}

// Hide puts a suggestion aside for good. With an ID only kind and ID count:
// the name may be written in several ways.
func (r *Discover) Hide(h model.Hidden) error {
	_, err := r.db.Exec(`INSERT OR IGNORE INTO discover_hidden (kind, id, name) SELECT ?1, ?2, ?3
		WHERE ?2 = '' OR NOT EXISTS (SELECT 1 FROM discover_hidden WHERE kind = ?1 AND id = ?2)`, h.Kind, h.ID, h.Name)
	return err
}

// Show takes that back, all rows of an ID.
func (r *Discover) Show(h model.Hidden) error {
	_, err := r.db.Exec("DELETE FROM discover_hidden WHERE kind = ?1 AND id = ?2 AND (?2 <> '' OR name = ?3)", h.Kind, h.ID, h.Name)
	return err
}

// Hidden returns what was put aside, by name.
func (r *Discover) Hidden() ([]model.Hidden, error) {
	return collect(r.db, "SELECT kind, id, name FROM discover_hidden ORDER BY kind, name COLLATE NOCASE, id",
		nil, func(row scanner) (model.Hidden, error) {
			var h model.Hidden
			err := row.Scan(&h.Kind, &h.ID, &h.Name)
			return h, err
		})
}
